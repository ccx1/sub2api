package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const vm2apiSaveBindingSQL = `UPDATE vm2api_account_bindings SET key_id=$4,key_ciphertext=$5,handoff_ciphertext=$6,
    credential_digest=$7,imported_digest=$8,identity_digest=$9,observed_state=$10,provider_state=$11::jsonb,updated_at=NOW()
    WHERE account_id=$1 AND generation=$2 AND lease_owner=$3 AND lease_until>NOW()`

func saveVM2APIBinding(ctx context.Context, exec sqlExecutor, l service.VM2APILease, b *service.VM2APIAccountBinding) error {
	providerState, err := json.Marshal(b.ProviderState)
	if err != nil {
		return err
	}
	if b.ProviderState == nil {
		providerState = []byte(`{}`)
	}
	result, err := exec.ExecContext(ctx, vm2apiSaveBindingSQL, l.AccountID, l.Generation, l.WorkerID, b.KeyID, b.KeyCiphertext, b.HandoffCiphertext, b.CredentialDigest, b.ImportedDigest, b.IdentityDigest, b.ObservedState, string(providerState))
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return service.ErrVM2APIChanged
	}
	return nil
}
func (r *vm2apiRepository) SaveBinding(ctx context.Context, l service.VM2APILease, b *service.VM2APIAccountBinding) error {
	return saveVM2APIBinding(ctx, r.db, l, b)
}

func (r *vm2apiRepository) CompleteReady(ctx context.Context, l service.VM2APILease, b *service.VM2APIAccountBinding) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	enabled, err := lockVM2APIEnabled(ctx, tx)
	if err != nil {
		return err
	}
	if !enabled {
		return service.ErrVM2APIChanged
	}
	state, err := readVM2APIAccount(tx.QueryRowContext(ctx, `SELECT `+vm2apiAccountColumns+` FROM accounts WHERE id=$1 FOR UPDATE`, l.AccountID))
	if err != nil {
		return err
	}
	if service.VM2APIDesiredState(state) != "ready" || state.Account.GetExtraString("vm2api_connection_id") != b.ConnectionID {
		return service.ErrVM2APIChanged
	}
	connection, err := scanVM2APIConnection(tx.QueryRowContext(ctx, `SELECT `+vm2apiConnectionColumns+` FROM vm2api_connections WHERE id=$1 FOR SHARE`, b.ConnectionID))
	if err != nil {
		return err
	}
	if service.VM2APIEffectiveDesiredState(state, connection) != "ready" {
		return service.ErrVM2APIChanged
	}
	if err = saveVM2APIBinding(ctx, tx, l, b); err != nil {
		return err
	}
	metadata := service.VM2APIIdentityMetadata(state.Account)
	// 巡检每两分钟走一次这里；账号行已是同一结果时不改账号、不发调度事件，避免无谓的快照刷新。
	if !vm2apiReadyAccountChanged(state.Account, b.VMID, b.IdentityDigest, metadata, connection.HostingProvider()) {
		return tx.Commit()
	}
	if _, err = tx.ExecContext(ctx, `SET LOCAL sub2api.vm2api_worker_update='true'`); err != nil {
		return err
	}
	rawMetadata, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE accounts SET credentials=(credentials
        - 'access_token' - 'refresh_token' - 'id_token' - 'api_key' - 'session_key' - 'sessionKey'
        - 'accessToken' - 'refreshToken' - 'expires_at' - 'expiresAt'
		- 'codex_ticket' - 'codex_cookie' - 'cookie')||$4::jsonb,
        extra=COALESCE(extra,'{}'::jsonb)||jsonb_build_object('vm2api_state','ready','vm2api_vm_id',$2::text,
			'vm2api_identity_digest',$3::text,'vm2api_provider',$5::text),updated_at=NOW() WHERE id=$1`, l.AccountID, b.VMID, b.IdentityDigest, string(rawMetadata), connection.HostingProvider())
	if err != nil {
		return err
	}
	if err = enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &l.AccountID, nil, nil); err != nil {
		return err
	}
	return tx.Commit()
}

// 与 CompleteReady 中 UPDATE 移除的凭证键保持一致。
var vm2apiHandoffStrippedCredentialKeys = []string{
	"access_token", "refresh_token", "id_token", "api_key", "session_key", "sessionKey",
	"accessToken", "refreshToken", "expires_at", "expiresAt", "codex_ticket", "codex_cookie", "cookie",
}

func vm2apiReadyAccountChanged(a *service.Account, vmID, identityDigest string, metadata map[string]any, provider ...string) bool {
	if a == nil || a.GetExtraString(service.VM2APIStateExtraKey) != "ready" ||
		a.GetExtraString("vm2api_vm_id") != vmID || a.GetExtraString("vm2api_identity_digest") != identityDigest {
		return true
	}
	if len(provider) > 0 && a.GetExtraString("vm2api_provider") != provider[0] {
		return true
	}
	for _, key := range vm2apiHandoffStrippedCredentialKeys {
		if _, exists := a.Credentials[key]; exists {
			return true
		}
	}
	for key, value := range metadata {
		text, _ := value.(string)
		if a.GetCredential(key) != text {
			return true
		}
	}
	return false
}

// demoteVM2APIAccountState 把绑定当前状态同步到账号快照里的 vm2api_state。
// 只降级不升级：ready 只能由 CompleteReady 写入；调用方须已按 account -> binding 顺序持有账号行锁。
func demoteVM2APIAccountState(ctx context.Context, tx *sql.Tx, accountID int64, observed string) error {
	if observed == "" || observed == "ready" {
		return nil
	}
	result, err := tx.ExecContext(ctx, `UPDATE accounts SET extra=COALESCE(extra,'{}'::jsonb)||jsonb_build_object('vm2api_state',$2::text),updated_at=NOW()
        WHERE id=$1 AND deleted_at IS NULL AND COALESCE(extra->>'vm2api_state','')<>$2`, accountID, observed)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil || count == 0 {
		return err
	}
	return enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &accountID, nil, nil)
}

func (r *vm2apiRepository) FinishWork(ctx context.Context, l service.VM2APILease, delay time.Duration, message string) error {
	diagnostic := service.VM2APIDecodeSyncError(message)
	success := message == "" || (diagnostic != nil && diagnostic.Recovered)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// 与账号业务事务保持 account -> binding 的加锁顺序，随后才能在同一事务里降级调度镜像。
	if _, err = tx.ExecContext(ctx, `SELECT id FROM accounts WHERE id=$1 FOR UPDATE`, l.AccountID); err != nil {
		return err
	}
	var observed string
	err = tx.QueryRowContext(ctx, `UPDATE vm2api_account_bindings SET lease_owner='',lease_until=NULL,
        next_attempt_at=NOW()+($4 * INTERVAL '1 second'),last_error=$5,
        last_sync_at=CASE WHEN $7 THEN NOW() ELSE last_sync_at END,
        attempts=CASE WHEN $7 THEN 0 ELSE attempts END,
        observed_state=CASE WHEN NOT $7 AND desired_state='ready' THEN
            CASE WHEN $6='ready' AND observed_state='ready' THEN 'ready'
                 WHEN $6='ready' THEN 'retrying' ELSE $6 END
            ELSE observed_state END,
        updated_at=NOW() WHERE account_id=$1 AND generation=$2 AND lease_owner=$3 AND lease_until>NOW()
        RETURNING observed_state`, l.AccountID, l.Generation, l.WorkerID, delay.Seconds(), message, service.VM2APIFailureState(message), success).Scan(&observed)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrVM2APIChanged
	}
	if err != nil {
		return err
	}
	if err = demoteVM2APIAccountState(ctx, tx, l.AccountID, observed); err != nil {
		return err
	}
	return tx.Commit()
}

var _ sqlExecutor = (*sql.DB)(nil)
