package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

type vm2apiRepository struct{ db *sql.DB }

func NewVM2APIRepository(db *sql.DB) service.VM2APIRepository { return &vm2apiRepository{db: db} }

const vm2apiConnectionColumns = `id,name,base_url,management_key_ciphertext,tenant_user_id,runtime_type,proxy_id,enabled,provider`

type vm2apiScanner interface{ Scan(...any) error }

func scanVM2APIConnection(row vm2apiScanner) (*service.VM2APIConnection, error) {
	c := &service.VM2APIConnection{}
	err := row.Scan(&c.ID, &c.Name, &c.BaseURL, &c.ManagementKeyCiphertext, &c.TenantUserID, &c.RuntimeType, &c.ProxyID, &c.Enabled, &c.Provider)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return c, err
}
func (r *vm2apiRepository) ListConnections(ctx context.Context) ([]service.VM2APIConnection, error) {
	rows, err := r.featureReader(ctx).QueryContext(ctx, `SELECT `+vm2apiConnectionColumns+` FROM vm2api_connections ORDER BY created_at,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []service.VM2APIConnection{}
	for rows.Next() {
		c, e := scanVM2APIConnection(rows)
		if e != nil {
			return nil, e
		}
		items = append(items, *c)
	}
	return items, rows.Err()
}
func (r *vm2apiRepository) GetConnection(ctx context.Context, id string) (*service.VM2APIConnection, error) {
	return scanVM2APIConnection(r.featureReader(ctx).QueryRowContext(ctx, `SELECT `+vm2apiConnectionColumns+` FROM vm2api_connections WHERE id=$1`, id))
}
func (r *vm2apiRepository) SaveConnection(ctx context.Context, c *service.VM2APIConnection) error {
	result, err := r.db.ExecContext(ctx, `INSERT INTO vm2api_connections(`+vm2apiConnectionColumns+`) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)
        ON CONFLICT(id) DO UPDATE SET name=EXCLUDED.name,base_url=EXCLUDED.base_url,
        management_key_ciphertext=EXCLUDED.management_key_ciphertext,tenant_user_id=EXCLUDED.tenant_user_id,
		runtime_type=EXCLUDED.runtime_type,proxy_id=EXCLUDED.proxy_id,enabled=EXCLUDED.enabled,provider=EXCLUDED.provider,updated_at=NOW()
        WHERE vm2api_connections.provider=EXCLUDED.provider`, c.ID, c.Name, c.BaseURL, c.ManagementKeyCiphertext, c.TenantUserID, c.RuntimeType, c.ProxyID, c.Enabled, c.HostingProvider())
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		return errors.New("外部托管类型已变化，请刷新后新增连接")
	}
	return err
}

const vm2apiBindingColumns = `account_id,connection_id,vm_id,key_id,key_ciphertext,handoff_ciphertext,credential_digest,imported_digest,identity_digest,desired_state,observed_state,generation,last_error,last_sync_at,attempts,provider_state`

func scanVM2APIBinding(row vm2apiScanner) (*service.VM2APIAccountBinding, error) {
	b := &service.VM2APIAccountBinding{}
	var last sql.NullTime
	var providerState []byte
	err := row.Scan(&b.AccountID, &b.ConnectionID, &b.VMID, &b.KeyID, &b.KeyCiphertext, &b.HandoffCiphertext, &b.CredentialDigest, &b.ImportedDigest, &b.IdentityDigest, &b.DesiredState, &b.ObservedState, &b.Generation, &b.LastError, &last, &b.Attempts, &providerState)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if last.Valid {
		b.LastSyncAt = &last.Time
	}
	if err == nil && len(providerState) > 0 {
		err = json.Unmarshal(providerState, &b.ProviderState)
	}
	return b, err
}
func (r *vm2apiRepository) GetBinding(ctx context.Context, id int64) (*service.VM2APIAccountBinding, error) {
	return scanVM2APIBinding(r.featureReader(ctx).QueryRowContext(ctx, `SELECT `+vm2apiBindingColumns+` FROM vm2api_account_bindings WHERE account_id=$1`, id))
}
func (r *vm2apiRepository) ListAccountBindings(ctx context.Context) ([]service.VM2APIAccountBinding, error) {
	rows, err := r.featureReader(ctx).QueryContext(ctx, `SELECT `+vm2apiBindingColumns+` FROM vm2api_account_bindings ORDER BY account_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []service.VM2APIAccountBinding{}
	for rows.Next() {
		b, e := scanVM2APIBinding(rows)
		if e != nil {
			return nil, e
		}
		items = append(items, *b)
	}
	return items, rows.Err()
}

const vm2apiAccountColumns = `id,name,platform,type,credentials,extra,status,schedulable,concurrency,deleted_at,expires_at,auto_pause_on_expired`

func readVM2APIAccount(row vm2apiScanner) (*service.VM2APIAccountState, error) {
	a := &service.Account{}
	var credentials, extra []byte
	var deleted sql.NullTime
	err := row.Scan(&a.ID, &a.Name, &a.Platform, &a.Type, &credentials, &extra, &a.Status, &a.Schedulable, &a.Concurrency, &deleted, &a.ExpiresAt, &a.AutoPauseOnExpired)
	if errors.Is(err, sql.ErrNoRows) {
		return &service.VM2APIAccountState{Deleted: true}, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(credentials, &a.Credentials); err != nil {
		return nil, err
	}
	if len(extra) > 0 {
		if err = json.Unmarshal(extra, &a.Extra); err != nil {
			return nil, err
		}
	}
	return &service.VM2APIAccountState{Account: a, Deleted: deleted.Valid}, nil
}
func (r *vm2apiRepository) CurrentAccount(ctx context.Context, id int64) (*service.VM2APIAccountState, error) {
	return readVM2APIAccount(r.featureReader(ctx).QueryRowContext(ctx, `SELECT `+vm2apiAccountColumns+` FROM accounts WHERE id=$1`, id))
}

func (r *vm2apiRepository) DiscoverAccounts(ctx context.Context) error {
	rows, err := r.db.QueryContext(ctx, `SELECT a.id FROM accounts a LEFT JOIN vm2api_account_bindings b ON b.account_id=a.id
        WHERE a.extra->>'execution_mode'='vm2api' AND a.deleted_at IS NULL
            AND (b.account_id IS NULL OR (b.observed_state='deleted' AND
                (COALESCE(a.credentials->>'access_token','')<>'' OR COALESCE(a.credentials->>'refresh_token','')<>'')))
        UNION SELECT account_id FROM vm2api_account_bindings WHERE observed_state<>'deleted'
            AND next_attempt_at<=NOW() AND (lease_until IS NULL OR lease_until<NOW())`)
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
	return r.refreshDiscoveredAccounts(ctx, ids)
}
func (r *vm2apiRepository) ReconcileAccount(ctx context.Context, id int64) error {
	return r.refreshAccount(ctx, id, true)
}

func (r *vm2apiRepository) refreshAccount(ctx context.Context, id int64, force bool) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	enabled, err := lockVM2APIEnabled(ctx, tx)
	if err != nil {
		return err
	}
	lock := ""
	if !force {
		// 后台发现遇到正在变更的账号立即跳过，人工同步仍保留原来的等待语义。
		lock = " NOWAIT"
	}
	state, err := readVM2APIAccount(tx.QueryRowContext(ctx, `SELECT `+vm2apiAccountColumns+` FROM accounts WHERE id=$1 FOR UPDATE`+lock, id))
	if err != nil {
		return err
	}
	conn := ""
	if state.Account != nil {
		conn = state.Account.GetExtraString("vm2api_connection_id")
	}
	var connection *service.VM2APIConnection
	if conn != "" {
		connection, err = scanVM2APIConnection(tx.QueryRowContext(ctx, `SELECT `+vm2apiConnectionColumns+` FROM vm2api_connections WHERE id=$1 FOR SHARE`+lock, conn))
		if err != nil {
			return err
		}
	}
	b, err := scanVM2APIBinding(tx.QueryRowContext(ctx, `SELECT `+vm2apiBindingColumns+` FROM vm2api_account_bindings WHERE account_id=$1 FOR UPDATE`+lock, id))
	if err != nil {
		return err
	}
	desiredForConnection := service.VM2APIEffectiveDesiredState(state, connection)
	if desiredForConnection == "ready" && !enabled {
		desiredForConnection = "stopped"
	}
	desired := desiredForConnection
	if b == nil {
		if desired == "deleted" || conn == "" {
			return tx.Commit()
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO vm2api_account_bindings(account_id,connection_id,vm_id,desired_state)
            SELECT $1,id,$3,$4 FROM vm2api_connections WHERE id=$2 ON CONFLICT(account_id) DO NOTHING`, id, conn, "sub2api-"+uuid.NewString(), desired)
		if err != nil {
			return err
		}
		if err = demoteVM2APIAccountState(ctx, tx, id, "pending"); err != nil {
			return err
		}
		return tx.Commit()
	}
	if conn != b.ConnectionID {
		desired = "deleted"
	}
	if b.ObservedState == "deleted" && service.VM2APIDesiredState(state) != "deleted" && conn != "" && hasVM2APIImportCredentials(state.Account) {
		_, err = tx.ExecContext(ctx, `UPDATE vm2api_account_bindings SET connection_id=$2,vm_id=$3,
                key_id='',key_ciphertext='',handoff_ciphertext='',credential_digest='',imported_digest='',
				identity_digest='',provider_state='{}'::jsonb,desired_state=$4,observed_state='pending',generation=generation+1,
				attempts=0,last_error='',next_attempt_at=NOW(),updated_at=NOW() WHERE account_id=$1`, id, conn, "sub2api-"+uuid.NewString(), desiredForConnection)
		if err != nil {
			return err
		}
		if err = demoteVM2APIAccountState(ctx, tx, id, "pending"); err != nil {
			return err
		}
		return tx.Commit()
	}
	if force && b.DesiredState == desired && vm2apiSettledObservedState(b.ObservedState) {
		// 手动重新同步对已就绪/已停止的绑定只提前下一次检查，不先打回 pending：
		// 由检查结果决定是否降级，避免管理接口限流时把正常接单的账号拉下线。
		if _, err = tx.ExecContext(ctx, `UPDATE vm2api_account_bindings SET next_attempt_at=NOW(),updated_at=NOW() WHERE account_id=$1`, id); err != nil {
			return err
		}
		return tx.Commit()
	}
	if b.DesiredState != desired || force {
		_, err = tx.ExecContext(ctx, `UPDATE vm2api_account_bindings SET desired_state=$2,observed_state='pending',generation=generation+1,next_attempt_at=NOW(),updated_at=NOW() WHERE account_id=$1`, id, desired)
		if err != nil {
			return err
		}
		if err = demoteVM2APIAccountState(ctx, tx, id, "pending"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func vm2apiSettledObservedState(state string) bool {
	return state == "ready" || state == "stopped" || state == "deleted"
}

func hasVM2APIImportCredentials(a *service.Account) bool {
	for _, key := range []string{"access_token", "refresh_token", "id_token", "api_key", "session_key", "sessionKey"} {
		if value, ok := a.Credentials[key].(string); ok && value != "" {
			return true
		}
	}
	return false
}

func (r *vm2apiRepository) ClaimWork(ctx context.Context, worker string, ttl time.Duration, excludedConnections []string) (*service.VM2APIWork, error) {
	if excludedConnections == nil {
		excludedConnections = []string{}
	}
	b, err := scanVM2APIBinding(r.db.QueryRowContext(ctx, `UPDATE vm2api_account_bindings SET lease_owner=$1,
        lease_until=NOW()+($2 * INTERVAL '1 second'),attempts=attempts+1
        WHERE account_id=(SELECT account_id FROM vm2api_account_bindings
            WHERE next_attempt_at<=NOW() AND (lease_until IS NULL OR lease_until<NOW()) AND observed_state<>'deleted'
              AND NOT (connection_id = ANY($3::text[]))
            ORDER BY CASE desired_state WHEN 'deleted' THEN 0 WHEN 'stopped' THEN 1 ELSE 2 END,next_attempt_at
            LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING `+vm2apiBindingColumns, worker, ttl.Seconds(), pq.Array(excludedConnections)))
	if err != nil || b == nil {
		return nil, err
	}
	return &service.VM2APIWork{Binding: b, Lease: service.VM2APILease{AccountID: b.AccountID, Generation: b.Generation, WorkerID: worker}}, nil
}
