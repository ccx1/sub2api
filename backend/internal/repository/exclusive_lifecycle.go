package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *exclusiveHostingRepository) Revoke(ctx context.Context, adminID, eventID int64, reason string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockAdmissionRules(ctx, tx); err != nil {
		return err
	}
	event, err := scanExclusiveEvent(tx.QueryRowContext(ctx, `SELECT `+exclusiveEventColumns+` FROM exclusive_grant_events WHERE id=$1`, eventID))
	if errors.Is(err, sql.ErrNoRows) {
		return exclusiveError("EXCLUSIVE_ACTIVATION_NOT_REVOCABLE", "激活记录不存在")
	}
	if err != nil {
		return err
	}
	if _, err = exclusiveCodeBy(ctx, tx, "c.id", event.RedeemCodeID, true); err != nil {
		return err
	}
	if err = lockSharedAccount(ctx, tx, 0, event.AccountID); err != nil {
		return err
	}
	var currentID int64
	var expires time.Time
	var revoked *time.Time
	err = tx.QueryRowContext(ctx, `SELECT event_id,expires_at,revoked_at FROM exclusive_account_grants WHERE account_id=$1 FOR UPDATE`, event.AccountID).Scan(&currentID, &expires, &revoked)
	if err != nil {
		return err
	}
	if currentID != eventID || revoked != nil || !expires.After(time.Now()) || event.Status != "active" {
		return exclusiveError("EXCLUSIVE_ACTIVATION_NOT_REVOCABLE", "只能撤销当前有效的激活")
	}
	if err = finishExclusiveGrant(ctx, tx, event.AccountID, "admin_revoked", &adminID, reason); err != nil {
		return err
	}
	if err = exclusiveAudit(ctx, tx, event.RedeemCodeID, adminID, "revoke_activation", event, map[string]any{"event_id": eventID, "status": "revoked"}, reason); err != nil {
		return err
	}
	return tx.Commit()
}
func finishExclusiveGrant(ctx context.Context, exec sqlExecutor, accountID int64, kind string, actor *int64, reason string) error {
	rows, err := exec.QueryContext(ctx, `SELECT group_id,event_id FROM exclusive_account_grants WHERE account_id=$1`, accountID)
	if err != nil {
		return err
	}
	if !rows.Next() {
		err = rows.Err()
		rows.Close()
		return err
	}
	var groupID, eventID int64
	err = rows.Scan(&groupID, &eventID)
	rows.Close()
	if err != nil {
		return err
	}
	if err = finishExclusiveQualityAdmission(ctx, exec, accountID); err != nil {
		return err
	}
	if _, err = exec.ExecContext(ctx, `DELETE FROM account_groups WHERE account_id=$1 AND group_id=$2`, accountID, groupID); err != nil {
		return err
	}
	status := "expired"
	if kind == "admin_revoked" {
		status = "revoked"
	}
	if kind == "account_deleted" {
		status = "account_deleted"
	}
	_, err = exec.ExecContext(ctx, `UPDATE exclusive_account_grants SET revoked_at=CASE WHEN $2::text='expired' THEN revoked_at ELSE COALESCE(revoked_at,NOW()) END,revoke_kind=CASE WHEN $2::text='expired' THEN revoke_kind ELSE $2::text END,finalized_at=NOW(),version=version+1,updated_at=NOW() WHERE account_id=$1`, accountID, kind)
	if err != nil {
		return err
	}
	_, err = exec.ExecContext(ctx, `UPDATE exclusive_grant_events SET status=$2::text,revoked_at=CASE WHEN $2::text='expired' THEN revoked_at ELSE NOW() END,revoked_by=$3,revoke_reason=$4 WHERE id=$1 AND status='active'`, eventID, status, actor, reason)
	if err != nil {
		return err
	}
	_, err = exec.ExecContext(ctx, `UPDATE accounts SET extra=(COALESCE(extra,'{}')-'exclusive_active'-'exclusive_expires_at'-'exclusive_group_id'-'exclusive_with_proxy'),updated_at=NOW() WHERE id=$1`, accountID)
	if err != nil {
		return err
	}
	return enqueueSchedulerOutbox(ctx, exec, service.SchedulerOutboxEventAccountChanged, &accountID, nil, buildSchedulerGroupPayload([]int64{groupID}))
}

// 调用者在账号写入前先锁质检规则，删除不能先持有账号锁再反向锁规则。
func FinishExclusiveAccountDeletion(ctx context.Context, exec sqlExecutor, accountID int64) error {
	return finishExclusiveGrant(ctx, exec, accountID, "account_deleted", nil, "账号已删除")
}
func (r *exclusiveHostingRepository) FinalizeExpired(ctx context.Context, limit int) (int, error) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err = lockAdmissionRules(ctx, tx); err != nil {
		return 0, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT account_id,redeem_code_id FROM exclusive_account_grants WHERE expires_at<=NOW() AND finalized_at IS NULL ORDER BY redeem_code_id,account_id LIMIT $1`, limit)
	if err != nil {
		return 0, err
	}
	type item struct{ account, code int64 }
	items := []item{}
	for rows.Next() {
		var v item
		if err = rows.Scan(&v.account, &v.code); err != nil {
			rows.Close()
			return 0, err
		}
		items = append(items, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	for _, v := range items {
		if _, err = exclusiveCodeBy(ctx, tx, "c.id", v.code, true); err != nil {
			return 0, err
		}
		var id int64
		if err = tx.QueryRowContext(ctx, `SELECT id FROM accounts WHERE id=$1 FOR UPDATE`, v.account).Scan(&id); err != nil {
			return 0, err
		}
		var eligible bool
		if err = tx.QueryRowContext(ctx, `SELECT expires_at<=NOW() AND finalized_at IS NULL FROM exclusive_account_grants WHERE account_id=$1 FOR UPDATE`, v.account).Scan(&eligible); err != nil {
			return 0, err
		}
		if !eligible {
			continue
		}
		if err = finishExclusiveGrant(ctx, tx, v.account, "expired", nil, ""); err != nil {
			return 0, err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE redeem_codes c SET status=CASE WHEN s.disabled THEN 'disabled' ELSE 'expired' END FROM exclusive_code_specs s WHERE s.redeem_code_id=c.id AND s.service_expires_at<=NOW()`)
	if err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return len(items), nil
}
