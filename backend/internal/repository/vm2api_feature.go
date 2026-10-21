package repository

import (
	"context"
	"database/sql"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const vm2apiFeatureReadSQL = `SELECT COALESCE((SELECT value FROM settings WHERE key=$1),'true')`
const vm2apiFeatureSharedLockSQL = `SELECT pg_advisory_xact_lock_shared(hashtextextended('sub2api.vm2api_enabled',0))`
const vm2apiFeatureWriteLockSQL = `SELECT pg_advisory_xact_lock(hashtextextended('sub2api.vm2api_enabled',0))`

type vm2apiFeatureReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type vm2apiFeatureTxKey struct{}

type vm2apiFeatureTransaction struct {
	db *sql.DB
	tx *sql.Tx
}

func (r *vm2apiRepository) featureReader(ctx context.Context) vm2apiFeatureReader {
	if guarded, ok := ctx.Value(vm2apiFeatureTxKey{}).(vm2apiFeatureTransaction); ok && guarded.db == r.db {
		return guarded.tx
	}
	return r.db
}

func readVM2APIEnabled(ctx context.Context, reader vm2apiFeatureReader) (bool, error) {
	var value string
	if err := reader.QueryRowContext(ctx, vm2apiFeatureReadSQL, service.VM2APIEnabledSettingKey).Scan(&value); err != nil {
		return false, err
	}
	return strconv.ParseBool(value)
}

func lockVM2APIEnabled(ctx context.Context, tx *sql.Tx) (bool, error) {
	if _, err := tx.ExecContext(ctx, vm2apiFeatureSharedLockSQL); err != nil {
		return false, err
	}
	return readVM2APIEnabled(ctx, tx)
}

func (r *vm2apiRepository) VM2APIEnabled(ctx context.Context) (bool, error) {
	return readVM2APIEnabled(ctx, r.featureReader(ctx))
}

func (r *vm2apiRepository) WithVM2APIFeatureMutation(ctx context.Context, ready bool, mutate func(context.Context) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// 与所有实例的开关写入互斥，关闭成功后不会出现迟到的启动/启用密钥。
	if _, err = tx.ExecContext(ctx, vm2apiFeatureSharedLockSQL); err != nil {
		return err
	}
	if ready {
		enabled, err := readVM2APIEnabled(ctx, tx)
		if err != nil {
			return err
		}
		if !enabled {
			return service.ErrVM2APIChanged
		}
	}
	// 回调校验复用持锁事务，单连接池也不能再次借用连接。
	guarded := context.WithValue(ctx, vm2apiFeatureTxKey{}, vm2apiFeatureTransaction{db: r.db, tx: tx})
	if err = mutate(guarded); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *vm2apiRepository) SetVM2APIEnabled(ctx context.Context, enabled bool) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, vm2apiFeatureWriteLockSQL); err != nil {
		return err
	}
	previous, err := readVM2APIEnabled(ctx, tx)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES($1,$2,NOW())
		ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value,updated_at=NOW()`, service.VM2APIEnabledSettingKey, strconv.FormatBool(enabled)); err != nil {
		return err
	}
	if previous != enabled {
		if err = queueVM2APIFeatureChange(ctx, tx, enabled); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func queueVM2APIFeatureChange(ctx context.Context, tx *sql.Tx, enabled bool) error {
	// 总开关只控制运行态，保留连接开关、账号人工停用和远端凭证。
	rows, err := tx.QueryContext(ctx, `UPDATE accounts SET extra=COALESCE(extra,'{}'::jsonb)||
		jsonb_build_object('vm2api_state','pending'),updated_at=NOW()
		WHERE extra->>'execution_mode'='vm2api' AND deleted_at IS NULL RETURNING id`)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	// 与账号业务事务保持 account -> binding 的加锁顺序。
	// 已确认停止、只差删除的清理绑定保留 stopped：切回本地的账号不因总开关切换重新被挡住。
	_, err = tx.ExecContext(ctx, `UPDATE vm2api_account_bindings SET
		desired_state=CASE WHEN desired_state='deleted' THEN 'deleted' WHEN $1 THEN desired_state ELSE 'stopped' END,
		observed_state=CASE WHEN desired_state='deleted' AND observed_state='stopped' THEN 'stopped' ELSE 'pending' END,generation=generation+1,
		next_attempt_at=NOW(),attempts=0,last_error='',updated_at=NOW() WHERE observed_state<>'deleted'`, enabled)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err = enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &id, nil, nil); err != nil {
			return err
		}
	}
	return nil
}

var _ service.VM2APIFeatureRepository = (*vm2apiRepository)(nil)
