package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *exclusiveHostingRepository) Activate(ctx context.Context, in service.ExclusiveActivationInput) (*service.ExclusiveActivationResult, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = lockAdmissionRules(ctx, tx); err != nil {
		return nil, err
	}
	cfg, err := exclusiveSettings(ctx, tx)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, exclusiveError("EXCLUSIVE_DISABLED", "独享托管尚未开放")
	}
	code, err := exclusiveCodeBy(ctx, tx, "c.code", in.Code, true)
	if err != nil {
		return nil, err
	}
	prior, err := exclusiveIdempotentEvent(ctx, tx, in)
	if err != nil {
		return nil, err
	}
	if prior != nil {
		if prior.RedeemCodeID != code.ID {
			return nil, exclusiveError("EXCLUSIVE_IDEMPOTENCY_CONFLICT", "幂等键已用于其他兑换")
		}
		state, err := readExclusiveAccountState(ctx, tx, in.AccountID)
		return &service.ExclusiveActivationResult{Exclusive: state, Activation: prior}, err
	}
	if err = validateExclusiveCodeUse(code, in.UserID); err != nil {
		return nil, err
	}
	if err = lockSharedAccount(ctx, tx, in.UserID, in.AccountID); err != nil {
		return nil, err
	}
	a, err := lockAdmissionAccount(ctx, tx, in.AccountID)
	if err != nil {
		return nil, err
	}
	identity, err := validateExclusiveActivationAccount(ctx, tx, a, code, in.UserID)
	if err != nil {
		return nil, err
	}
	var oldExpiry time.Time
	err = tx.QueryRowContext(ctx, `SELECT expires_at FROM exclusive_account_grants WHERE account_id=$1 AND revoked_at IS NULL FOR UPDATE`, in.AccountID).Scan(&oldExpiry)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if oldExpiry.After(time.Now()) {
		return nil, exclusiveError("EXCLUSIVE_ALREADY_ACTIVE", "独享仍有效，不支持提前续费")
	}
	var exists bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM exclusive_grant_events WHERE redeem_code_id=$1 AND upstream_identity=$2 AND status<>'revoked')`, code.ID, identity).Scan(&exists); err != nil {
		return nil, err
	}
	if exists {
		return nil, exclusiveError("EXCLUSIVE_CODE_USED_FOR_ACCOUNT", "该兑换码已用于此上游账号")
	}
	groupID, err := ensureExclusiveUserGroup(ctx, tx, in.UserID, a.Platform)
	if err != nil {
		return nil, err
	}
	event, err := activateExclusiveGrant(ctx, tx, in, a.Account, code, identity, groupID)
	if err != nil {
		return nil, err
	}
	a.Extra[service.ExclusiveModeKey] = true
	a.Extra[service.ExclusiveActiveKey] = true
	a.Extra[service.ExclusiveExpiresAtKey] = event.ExpiresAt.Format(time.RFC3339Nano)
	a.Extra[service.ExclusiveGroupIDKey] = groupID
	a.Extra[service.ExclusiveWithProxyKey] = code.WithProxy
	a.Extra[service.SharedPoolDispatchConsentKey] = false
	a.Extra[service.SharedPoolEnabledKey] = false
	a.GroupIDs, err = sharedAccountGroupIDs(ctx, tx, a.ID)
	if err != nil {
		return nil, err
	}
	if err = reconcileExclusiveQualityAdmission(ctx, tx, a.Account, groupID); err != nil {
		return nil, err
	}
	if err = enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &a.ID, nil, nil); err != nil {
		return nil, err
	}
	state, err := readExclusiveAccountState(ctx, tx, a.ID)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, exclusiveTranslateError(err)
	}
	result := &service.ExclusiveActivationResult{Exclusive: state, Activation: event}
	if !code.WithProxy && a.IsRandomProxy() {
		result.Warning = "请配置自有固定代理，配置后可自用并进行质检"
	}
	return result, nil
}
func validateExclusiveCodeUse(code *service.ExclusiveCode, userID int64) error {
	if code.BoundUserID != nil && *code.BoundUserID != userID {
		return exclusiveError("EXCLUSIVE_CODE_BOUND", "兑换码已绑定其他用户")
	}
	switch code.Status {
	case "disabled":
		return exclusiveError("EXCLUSIVE_CODE_DISABLED", "兑换码已停用")
	case "expired":
		return exclusiveError("EXCLUSIVE_CODE_EXPIRED", "兑换码已到期")
	case "used":
		return exclusiveError("EXCLUSIVE_CODE_USED", "兑换码次数已用完")
	}
	return nil
}
func validateExclusiveActivationAccount(ctx context.Context, tx *sql.Tx, a *admissionAccount, code *service.ExclusiveCode, userID int64) (string, error) {
	if a.IsVM2APIExecution() && !code.WithProxy {
		return "", exclusiveError("VM2API_EXCLUSIVE_PROXY_UNSUPPORTED", "VM 托管尚不支持自有代理独享，请使用含平台代理的独享码或本地执行")
	}
	if a.DeletedAt != nil || a.Platform != code.Platform {
		return "", exclusiveError("EXCLUSIVE_ACCOUNT_INVALID", "账号已删除或平台不符")
	}
	var enabled, disabled, selected, ownerActive bool
	var identity, source string
	err := tx.QueryRowContext(ctx, `SELECT s.enabled,s.admin_disabled,s.exclusive_mode,COALESCE(s.upstream_identity,''),COALESCE(s.upstream_identity_source,''),u.status='active' AND u.deleted_at IS NULL FROM shared_pool_accounts s JOIN users u ON u.id=s.owner_user_id WHERE s.account_id=$1 AND s.owner_user_id=$2`, a.ID, userID).Scan(&enabled, &disabled, &selected, &identity, &source, &ownerActive)
	if err != nil {
		return "", err
	}
	if enabled {
		return "", exclusiveError("EXCLUSIVE_SHARING_ACTIVE", "请先关闭共享")
	}
	if !selected {
		return "", exclusiveError("EXCLUSIVE_MODE_REQUIRED", "请先打开独享开关")
	}
	if disabled || !ownerActive {
		return "", exclusiveError("EXCLUSIVE_ACCOUNT_DISABLED", "账号或所有者已停用")
	}
	tier := service.SharedPoolOverviewTierForAccount(a.Account)
	if len(code.Tiers) > 0 && !slices.Contains(code.Tiers, tier) {
		return "", exclusiveError("EXCLUSIVE_TIER_MISMATCH", "账号档次不在兑换码允许范围内")
	}
	parsed := service.ExclusiveUpstreamIdentity(a.Platform, a.Credentials, a.Type)
	if parsed == "" && source != "admin" {
		return "", exclusiveError("EXCLUSIVE_IDENTITY_REQUIRED", "当前凭据无法核验上游身份，请联系管理员")
	}
	if identity != "" && parsed != "" && identity != parsed {
		return "", exclusiveError("EXCLUSIVE_IDENTITY_MISMATCH", "上游身份与登记信息不一致")
	}
	if identity == "" {
		identity = parsed
		source = "automatic"
	}
	if identity == "" {
		return "", exclusiveError("EXCLUSIVE_IDENTITY_REQUIRED", "无法识别上游身份，请联系管理员")
	}
	_, err = tx.ExecContext(ctx, `UPDATE shared_pool_accounts SET upstream_identity=$2,upstream_identity_source=$3,identity_released=FALSE WHERE account_id=$1`, a.ID, identity, source)
	return identity, exclusiveTranslateError(err)
}
func activateExclusiveGrant(ctx context.Context, tx *sql.Tx, in service.ExclusiveActivationInput, a *service.Account, code *service.ExclusiveCode, identity string, groupID int64) (*service.ExclusiveActivation, error) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	expires := now.AddDate(0, 0, code.ValidityDays)
	if code.ServiceExpiresAt != nil {
		expires = *code.ServiceExpiresAt
	}
	e := &service.ExclusiveActivation{AccountID: a.ID, OwnerUserID: in.UserID, RedeemCodeID: code.ID, UpstreamIdentity: identity, AccountTier: service.SharedPoolOverviewTierForAccount(a), WithProxy: code.WithProxy, ActivatedAt: now, ExpiresAt: expires, Status: "active"}
	err := tx.QueryRowContext(ctx, `INSERT INTO exclusive_grant_events(account_id,owner_user_id,redeem_code_id,upstream_identity,account_tier,with_proxy,activated_at,expires_at,idempotency_key) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, a.ID, in.UserID, code.ID, identity, e.AccountTier, code.WithProxy, now, expires, in.IdempotencyKey).Scan(&e.ID)
	if err != nil {
		return nil, exclusiveTranslateError(err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO exclusive_account_grants(account_id,owner_user_id,redeem_code_id,event_id,upstream_identity,with_proxy,group_id,activated_at,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)
 ON CONFLICT(account_id) DO UPDATE SET owner_user_id=EXCLUDED.owner_user_id,redeem_code_id=EXCLUDED.redeem_code_id,event_id=EXCLUDED.event_id,upstream_identity=EXCLUDED.upstream_identity,with_proxy=EXCLUDED.with_proxy,group_id=EXCLUDED.group_id,activated_at=EXCLUDED.activated_at,expires_at=EXCLUDED.expires_at,revoked_at=NULL,revoke_kind=NULL,finalized_at=NULL,version=exclusive_account_grants.version+1,updated_at=NOW()`, a.ID, in.UserID, code.ID, e.ID, identity, code.WithProxy, groupID, now, expires)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE exclusive_code_specs SET used_activations=used_activations+1,bound_user_id=CASE WHEN max_activations>1 THEN $2 ELSE bound_user_id END,service_started_at=COALESCE(service_started_at,$3),service_expires_at=COALESCE(service_expires_at,$4),updated_at=NOW() WHERE redeem_code_id=$1`, code.ID, in.UserID, now, expires)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE redeem_codes SET status=CASE WHEN $2>= $3 THEN 'used' ELSE 'active' END WHERE id=$1`, code.ID, code.UsedActivations+1, code.MaxActivations)
	if err != nil {
		return nil, err
	}
	patch, _ := json.Marshal(map[string]any{service.ExclusiveModeKey: true, service.ExclusiveActiveKey: true, service.ExclusiveExpiresAtKey: expires.Format(time.RFC3339Nano), service.ExclusiveGroupIDKey: groupID, service.ExclusiveWithProxyKey: code.WithProxy, service.SharedPoolDispatchConsentKey: false, service.SharedPoolEnabledKey: false})
	_, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=COALESCE(extra,'{}')||$2::jsonb,updated_at=NOW() WHERE id=$1`, a.ID, string(patch))
	return e, err
}
