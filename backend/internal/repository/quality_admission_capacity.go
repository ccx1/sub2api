package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func admissionMemberCount(ctx context.Context, tx *sql.Tx, policy *service.QualityAdmissionPolicy) (int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT a.id,a.platform,a.type,a.status,a.schedulable,a.credentials,a.extra,
		a.parent_account_id,a.expires_at,a.auto_pause_on_expired,a.rate_limit_reset_at,a.overload_until,
		a.temp_unschedulable_until,s.owner_user_id,s.enabled,s.admin_disabled,g.require_privacy_set,
		ag.allowed_models,g.model_allowlist
		FROM account_groups ag JOIN accounts a ON a.id=ag.account_id JOIN groups g ON g.id=ag.group_id
		LEFT JOIN shared_pool_accounts s ON s.account_id=a.id
		LEFT JOIN users owner ON owner.id=s.owner_user_id
		WHERE ag.group_id=$1 AND a.deleted_at IS NULL AND g.deleted_at IS NULL AND g.status='active'
		AND g.platform='openai' AND g.subscription_type='standard'
		AND (s.account_id IS NULL OR (owner.status='active' AND owner.deleted_at IS NULL))`, policy.TargetGroupID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		available, err := scanAdmissionAvailableMember(rows, policy)
		if err != nil {
			return 0, err
		}
		if available {
			count++
		}
	}
	return count, rows.Err()
}

func scanAdmissionAvailableMember(rows *sql.Rows, policy *service.QualityAdmissionPolicy) (bool, error) {
	a := &service.Account{}
	var credentials, extra, allowed, allowlist []byte
	var owner sql.NullInt64
	var enabled, disabled sql.NullBool
	var requirePrivacy bool
	err := rows.Scan(&a.ID, &a.Platform, &a.Type, &a.Status, &a.Schedulable, &credentials, &extra,
		&a.ParentAccountID, &a.ExpiresAt, &a.AutoPauseOnExpired, &a.RateLimitResetAt, &a.OverloadUntil,
		&a.TempUnschedulableUntil, &owner, &enabled, &disabled, &requirePrivacy, &allowed, &allowlist)
	if err != nil {
		return false, err
	}
	if err = json.Unmarshal(credentials, &a.Credentials); err != nil {
		return false, err
	}
	if len(extra) > 0 {
		if err = json.Unmarshal(extra, &a.Extra); err != nil {
			return false, err
		}
	}
	if a.Extra == nil {
		a.Extra = map[string]any{}
	}
	if owner.Valid {
		a.Extra[service.SharedPoolOwnerKey] = owner.Int64
		a.Extra[service.SharedPoolEnabledKey] = enabled.Bool
		a.Extra[service.SharedPoolAdminDisabledKey] = disabled.Bool
		if !enabled.Bool || disabled.Bool || !service.SharedPoolDispatchConsented(a) {
			return false, nil
		}
	} else if _, shared := a.Extra[service.SharedPoolOwnerKey]; shared {
		return false, nil
	}
	var models []string
	if len(allowed) > 0 {
		if err = json.Unmarshal(allowed, &models); err != nil {
			return false, err
		}
	}
	a.AccountGroups = []service.AccountGroup{{GroupID: policy.TargetGroupID, AllowedModels: models}}
	var groupModels service.GroupModelAllowlist
	if err = json.Unmarshal(allowlist, &groupModels); err != nil {
		return false, err
	}
	return a.IsOpenAIOAuth() && !a.IsShadow() && a.IsSchedulable() &&
		(a.ExpiresAt == nil || time.Now().Before(*a.ExpiresAt)) && (!requirePrivacy || a.IsPrivacySet()) &&
		a.IsModelSupportedInGroup(&policy.TargetGroupID, policy.ModelID) && groupModels.Allows(policy.ModelID), nil
}
