package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type admissionAccount struct {
	*service.Account
	DeletedAt  *time.Time
	Shared     bool
	Authorized bool
}

func lockAdmissionAccount(ctx context.Context, tx *sql.Tx, accountID int64) (*admissionAccount, error) {
	a := &admissionAccount{Account: &service.Account{}, Authorized: true}
	var credentials, extra []byte
	err := tx.QueryRowContext(ctx, `SELECT id,platform,type,status,schedulable,priority,credentials,extra,
		parent_account_id,expires_at,auto_pause_on_expired,rate_limit_reset_at,overload_until,
		temp_unschedulable_until,deleted_at FROM accounts WHERE id=$1 FOR UPDATE`, accountID).
		Scan(&a.ID, &a.Platform, &a.Type, &a.Status, &a.Schedulable, &a.Priority, &credentials, &extra,
			&a.ParentAccountID, &a.ExpiresAt, &a.AutoPauseOnExpired, &a.RateLimitResetAt, &a.OverloadUntil,
			&a.TempUnschedulableUntil, &a.DeletedAt)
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
	if a.Extra == nil {
		a.Extra = map[string]any{}
	}
	var enabled, disabled, exclusive bool
	var ownerID int64
	err = tx.QueryRowContext(ctx, `SELECT owner_user_id,enabled,admin_disabled,exclusive_mode FROM shared_pool_accounts WHERE account_id=$1 FOR UPDATE`, accountID).
		Scan(&ownerID, &enabled, &disabled, &exclusive)
	if err != nil && !admissionNoRows(err) {
		return nil, err
	}
	a.Shared = err == nil
	if a.Shared {
		a.Extra[service.SharedPoolOwnerKey] = ownerID
		a.Extra[service.ExclusiveModeKey] = exclusive
		a.Extra[service.SharedPoolEnabledKey], a.Extra[service.SharedPoolAdminDisabledKey] = enabled, disabled
		ownerActive, err := admissionOwnerActive(ctx, tx, ownerID)
		if err != nil {
			return nil, err
		}
		if a.Extra["exclusive_mode"] == true {
			active, err := authorizeExclusiveAdmission(ctx, tx, a, ownerID)
			if err != nil {
				return nil, err
			}
			a.Authorized = ownerActive && !disabled && active
		} else {
			a.Authorized = ownerActive && enabled && !disabled && service.SharedPoolDispatchConsented(a.Account)
		}
	} else if _, registered := a.Extra[service.SharedPoolOwnerKey]; registered {
		a.Authorized = false
	}
	return a, nil
}

func admissionOwnerActive(ctx context.Context, tx *sql.Tx, ownerID int64) (bool, error) {
	var active bool
	err := tx.QueryRowContext(ctx, `SELECT status='active' AND deleted_at IS NULL
		FROM users WHERE id=$1 FOR SHARE`, ownerID).Scan(&active)
	if admissionNoRows(err) {
		return false, nil
	}
	return active, err
}

func (a *admissionAccount) eligible(policy *service.QualityAdmissionPolicy) bool {
	return a != nil && a.DeletedAt == nil && a.Authorized &&
		service.QualityAdmissionAccountEligible(a.Account, *policy)
}

func admissionTarget(ctx context.Context, tx *sql.Tx, policy *service.QualityAdmissionPolicy) (*service.Group, error) {
	g := &service.Group{}
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT id,platform,status,subscription_type,is_exclusive,is_shared_pool,
		require_oauth_only,require_privacy_set,model_allowlist FROM groups WHERE id=$1 AND deleted_at IS NULL AND exclusive_owner_user_id IS NULL FOR SHARE`, policy.TargetGroupID).
		Scan(&g.ID, &g.Platform, &g.Status, &g.SubscriptionType, &g.IsExclusive, &g.IsSharedPool, &g.RequireOAuthOnly, &g.RequirePrivacySet, &raw)
	if admissionNoRows(err) {
		return nil, admissionInvalidGroup()
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &g.ModelAllowlist); err != nil {
		return nil, err
	}
	if g.Platform != service.PlatformOpenAI || !g.IsActive() || g.SubscriptionType != service.SubscriptionTypeStandard ||
		!g.ModelAllowlist.Allows(policy.ModelID) || service.ValidateSharedPoolGroup(g) != nil {
		return nil, admissionInvalidGroup()
	}
	return g, nil
}

func admissionGroupAllowsAccount(account *admissionAccount, group *service.Group, policy *service.QualityAdmissionPolicy) bool {
	return account.eligible(policy) && (!group.RequirePrivacySet || account.IsPrivacySet()) &&
		account.IsModelSupported(policy.ModelID)
}

func admissionGroupCompatible(ctx context.Context, tx *sql.Tx, account *admissionAccount, group *service.Group) (bool, error) {
	if group.Platform != account.Platform || !group.IsActive() || group.SubscriptionType != service.SubscriptionTypeStandard ||
		(group.RequirePrivacySet && !account.IsPrivacySet()) {
		return false, nil
	}
	if !account.Shared {
		return true, nil
	}
	if service.QualityAdmissionExclusiveActive(account.Account) {
		return service.ValidateSharedPoolGroup(group) == nil, nil
	}
	if sharedAccountDefaultGroupAllowed(group, account.Platform, account.Type, service.SharedPoolDispatchConsented(account.Account)) {
		return true, nil
	}
	return sharedAccountTierGroupAllowed(ctx, tx, account.Account, group)
}

func admissionGroupEligible(ctx context.Context, tx *sql.Tx, account *admissionAccount, group *service.Group, policy *service.QualityAdmissionPolicy) (bool, error) {
	if !admissionGroupAllowsAccount(account, group, policy) {
		return false, nil
	}
	return admissionGroupCompatible(ctx, tx, account, group)
}

func discoverAdmissionAccounts(ctx context.Context, tx *sql.Tx, policy *service.QualityAdmissionPolicy) error {
	if policy.SourceGroupID <= 0 {
		return nil
	}
	// 分组成员是唯一入口；不使用创建时间游标，手工移入旧账号同样发现。
	_, err := tx.ExecContext(ctx, `INSERT INTO quality_admission_candidates(account_id,rule_id,generation,next_check_at)
		SELECT a.id,$1::bigint,$2::bigint,NOW() FROM accounts a JOIN account_groups ag ON ag.account_id=a.id AND ag.group_id=$3
		LEFT JOIN shared_pool_accounts s ON s.account_id=a.id
		LEFT JOIN users owner ON owner.id=s.owner_user_id
		WHERE a.platform='openai' AND a.type='oauth' AND a.parent_account_id IS NULL
		AND a.deleted_at IS NULL AND a.status='active'
		AND (s.account_id IS NULL OR (NOT s.admin_disabled AND owner.status='active'
			AND owner.deleted_at IS NULL AND ((s.enabled AND a.extra->'shared_pool_dispatch_consent'='true'::jsonb)
			OR s.exclusive_mode)))
		AND (a.extra->'quality_admission_precheck'->>'rule_id' IS NULL OR
			a.extra->'quality_admission_precheck'->>'rule_id'=($1::bigint)::text)
		ON CONFLICT(account_id) DO NOTHING`, policy.ID, policy.Generation, policy.SourceGroupID)
	if err != nil {
		return err
	}
	items, err := admissionCandidates(ctx, tx, `WHERE rule_id=$1 AND status='pending' AND NOT COALESCE((membership->>'captured')::boolean,false) ORDER BY account_id`, policy.ID)
	if err != nil {
		return err
	}
	for _, candidate := range items {
		account, err := lockAdmissionAccount(ctx, tx, candidate.AccountID)
		if err != nil {
			return err
		}
		if _, err = prepareAdmissionCandidate(ctx, tx, candidate, account, policy); err != nil {
			return err
		}
		if err = saveAdmissionCandidate(ctx, tx, candidate); err != nil {
			return err
		}
	}
	return nil
}
