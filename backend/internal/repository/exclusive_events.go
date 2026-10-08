package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

const exclusiveEventColumns = `id,account_id,owner_user_id,redeem_code_id,upstream_identity,account_tier,with_proxy,activated_at,expires_at,status,revoked_at,revoked_by,revoke_reason`

func scanExclusiveEvent(row exclusiveScanner) (*service.ExclusiveActivation, error) {
	v := &service.ExclusiveActivation{}
	err := row.Scan(&v.ID, &v.AccountID, &v.OwnerUserID, &v.RedeemCodeID, &v.UpstreamIdentity, &v.AccountTier, &v.WithProxy, &v.ActivatedAt, &v.ExpiresAt, &v.Status, &v.RevokedAt, &v.RevokedBy, &v.RevokeReason)
	if err == nil && v.Status == "active" && !v.ExpiresAt.After(time.Now()) {
		v.Status = "expired"
	}
	return v, err
}
func exclusiveIdempotentEvent(ctx context.Context, tx *sql.Tx, in service.ExclusiveActivationInput) (*service.ExclusiveActivation, error) {
	v, err := scanExclusiveEvent(tx.QueryRowContext(ctx, `SELECT `+exclusiveEventColumns+` FROM exclusive_grant_events WHERE owner_user_id=$1 AND idempotency_key=$2`, in.UserID, in.IdempotencyKey))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if v.AccountID != in.AccountID {
		return nil, exclusiveError("EXCLUSIVE_IDEMPOTENCY_CONFLICT", "幂等键已用于其他账号")
	}
	return v, nil
}
func (r *exclusiveHostingRepository) ListActivations(ctx context.Context, codeID int64, page, size int) (*service.ExclusiveActivationPage, error) {
	page, size = exclusivePage(page, size)
	result := &service.ExclusiveActivationPage{Items: []service.ExclusiveActivation{}, Page: page, PageSize: size}
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM exclusive_grant_events WHERE redeem_code_id=$1`, codeID).Scan(&result.Total); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+exclusiveEventColumns+` FROM exclusive_grant_events WHERE redeem_code_id=$1 ORDER BY id DESC LIMIT $2 OFFSET $3`, codeID, size, (page-1)*size)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		item, err := scanExclusiveEvent(rows)
		if err != nil {
			return nil, err
		}
		result.Items = append(result.Items, *item)
	}
	return result, rows.Err()
}
func exclusiveTranslateError(err error) error {
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23505" {
		switch pg.Constraint {
		case "shared_pool_upstream_identity_active_idx":
			return exclusiveError("EXCLUSIVE_IDENTITY_EXISTS", "该上游账号已登记")
		case "exclusive_code_identity_once_idx":
			return exclusiveError("EXCLUSIVE_CODE_USED_FOR_ACCOUNT", "该兑换码已用于此上游账号")
		case "exclusive_activation_idempotency_idx":
			return exclusiveError("EXCLUSIVE_IDEMPOTENCY_CONFLICT", "兑换请求正在处理，请使用相同幂等键重试")
		}
	}
	return err
}
func ensureExclusiveUserGroup(ctx context.Context, tx *sql.Tx, userID int64, platform string) (int64, error) {
	// 锁 owner 序列化同一用户不同兑换码首次激活，保证只有一个平台私有组。
	var owner int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE id=$1 AND deleted_at IS NULL AND status='active' FOR UPDATE`, userID).Scan(&owner); err != nil {
		return 0, err
	}
	var id int64
	var status string
	err := tx.QueryRowContext(ctx, `SELECT g.id,g.status FROM groups g WHERE g.exclusive_owner_user_id=$1 AND g.platform=$2 AND g.deleted_at IS NULL`, userID, platform).Scan(&id, &status)
	if err == nil {
		if status != service.StatusActive {
			return 0, exclusiveError("EXCLUSIVE_GROUP_DISABLED", "私有分组已停用")
		}
		return id, ensureExclusiveGroupPermission(ctx, tx, userID, id)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO groups(name,platform,is_exclusive,is_shared_pool,subscription_type,rate_multiplier,status,exclusive_owner_user_id,created_at,updated_at,
 supported_model_scopes,messages_dispatch_model_config,model_allowlist,codex_models_manifest_config,reasoning_effort_mappings)
 VALUES('独享-'||($1::bigint)::text||'-'||$2::text,$2::text,TRUE,FALSE,'standard',1,'active',$1::bigint,NOW(),NOW(),'[]'::jsonb,'{}'::jsonb,'{}'::jsonb,'{}'::jsonb,'[]'::jsonb) RETURNING id`, userID, platform).Scan(&id)
	if err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO exclusive_user_groups(user_id,platform,group_id) VALUES($1,$2,$3)`, userID, platform, id); err != nil {
		return 0, err
	}
	if err = ensureExclusiveGroupPermission(ctx, tx, userID, id); err != nil {
		return 0, err
	}
	if err = enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventGroupChanged, nil, &id, nil); err != nil {
		return 0, err
	}
	return id, nil
}
func ensureExclusiveGroupPermission(ctx context.Context, tx *sql.Tx, userID, groupID int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO user_allowed_groups(user_id,group_id,created_at) VALUES($1,$2,NOW()) ON CONFLICT DO NOTHING`, userID, groupID)
	return err
}
