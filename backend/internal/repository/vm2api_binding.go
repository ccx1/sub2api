package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const vm2apiSaveBindingSQL = `UPDATE vm2api_account_bindings SET key_id=$4,key_ciphertext=$5,handoff_ciphertext=$6,
    credential_digest=$7,imported_digest=$8,identity_digest=$9,observed_state=$10,updated_at=NOW()
    WHERE account_id=$1 AND generation=$2 AND lease_owner=$3 AND lease_until>NOW()`

func saveVM2APIBinding(ctx context.Context, exec sqlExecutor, l service.VM2APILease, b *service.VM2APIAccountBinding) error {
	result, err := exec.ExecContext(ctx, vm2apiSaveBindingSQL, l.AccountID, l.Generation, l.WorkerID, b.KeyID, b.KeyCiphertext, b.HandoffCiphertext, b.CredentialDigest, b.ImportedDigest, b.IdentityDigest, b.ObservedState)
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
	if _, err = tx.ExecContext(ctx, `SET LOCAL sub2api.vm2api_worker_update='true'`); err != nil {
		return err
	}
	metadata, err := json.Marshal(service.VM2APIIdentityMetadata(state.Account))
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE accounts SET credentials=(credentials
        - 'access_token' - 'refresh_token' - 'id_token' - 'api_key' - 'session_key' - 'sessionKey'
        - 'accessToken' - 'refreshToken' - 'expires_at' - 'expiresAt'
		- 'codex_ticket' - 'codex_cookie' - 'cookie')||$4::jsonb,
        extra=COALESCE(extra,'{}'::jsonb)||jsonb_build_object('vm2api_state','ready','vm2api_vm_id',$2::text,
			'vm2api_identity_digest',$3::text),updated_at=NOW() WHERE id=$1`, l.AccountID, b.VMID, b.IdentityDigest, string(metadata))
	if err != nil {
		return err
	}
	if err = enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &l.AccountID, nil, nil); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *vm2apiRepository) FinishWork(ctx context.Context, l service.VM2APILease, delay time.Duration, message string) error {
	result, err := r.db.ExecContext(ctx, `UPDATE vm2api_account_bindings SET lease_owner='',lease_until=NULL,
        next_attempt_at=NOW()+($4 * INTERVAL '1 second'),last_error=$5,
        last_sync_at=CASE WHEN $5='' THEN NOW() ELSE last_sync_at END,
        observed_state=CASE WHEN $5<>'' AND desired_state='ready' THEN 'error' ELSE observed_state END,
        updated_at=NOW() WHERE account_id=$1 AND generation=$2 AND lease_owner=$3`, l.AccountID, l.Generation, l.WorkerID, delay.Seconds(), message)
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

var _ sqlExecutor = (*sql.DB)(nil)
