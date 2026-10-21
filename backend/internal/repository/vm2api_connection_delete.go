package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

var _ service.VM2APIConnectionDeleteRepository = (*vm2apiRepository)(nil)

const vm2apiDeleteReferenceLocksSQL = `LOCK TABLE settings, accounts IN EXCLUSIVE MODE`

const vm2apiDeleteAccountReferenceSQL = `SELECT EXISTS (
    SELECT 1 FROM accounts WHERE deleted_at IS NULL AND extra->>'vm2api_connection_id'=$1)`

const vm2apiDeleteBindingReferenceSQL = `SELECT EXISTS (
    SELECT 1 FROM vm2api_account_bindings WHERE connection_id=$1)`

func (r *vm2apiRepository) DeleteConnection(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin VM connection deletion: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// JSON 引用没有外键；EXCLUSIVE 还阻止 FOR UPDATE 后的锁升级，避免与托管提交互锁。
	if _, err = tx.ExecContext(ctx, vm2apiDeleteReferenceLocksSQL); err != nil {
		return fmt.Errorf("lock VM connection references: %w", err)
	}
	var lockedID string
	err = tx.QueryRowContext(ctx, `SELECT id FROM vm2api_connections WHERE id=$1 FOR UPDATE`, id).Scan(&lockedID)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrVM2APIConnectionNotFound
	}
	if err != nil {
		return fmt.Errorf("lock VM connection: %w", err)
	}
	if err = checkVM2APIDeleteReferences(ctx, tx, id); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM vm2api_connections WHERE id=$1`, id)
	if err != nil {
		return vm2apiConnectionDeleteError(err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read VM connection deletion result: %w", err)
	}
	if count == 0 {
		return service.ErrVM2APIConnectionNotFound
	}
	return vm2apiConnectionDeleteError(tx.Commit())
}

func checkVM2APIDeleteReferences(ctx context.Context, tx *sql.Tx, id string) error {
	for _, query := range []string{vm2apiDeleteAccountReferenceSQL, vm2apiDeleteBindingReferenceSQL} {
		var referenced bool
		if err := tx.QueryRowContext(ctx, query, id).Scan(&referenced); err != nil {
			return fmt.Errorf("check VM connection references: %w", err)
		}
		if referenced {
			return service.ErrVM2APIConnectionInUse
		}
	}
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=$1 FOR SHARE`, service.SettingKeyAccountImportSettings).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read VM import defaults: %w", err)
	}
	return checkVM2APIDeleteImportDefaults(raw, id)
}

func checkVM2APIDeleteImportDefaults(raw, id string) error {
	input := service.DefaultAccountImportSettings()
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if strings.TrimSpace(raw) == "null" || decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		return infraerrors.InternalServer("ACCOUNT_IMPORT_SETTINGS_INVALID", "已保存的账号导入默认设置无效，请重新配置后删除 VM 连接")
	}
	if strings.TrimSpace(input.VM2APIConnectionID) == id {
		return service.ErrVM2APIConnectionInUse
	}
	return nil
}

func vm2apiConnectionDeleteError(err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pq.Error
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return service.ErrVM2APIConnectionInUse.WithCause(err)
	}
	return fmt.Errorf("delete VM connection: %w", err)
}
