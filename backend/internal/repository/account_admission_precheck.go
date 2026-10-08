package repository

import (
	"context"
	"encoding/json"
	"slices"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *accountRepository) PrepareQualityAdmission(ctx context.Context, account *service.Account) error {
	if account == nil || !account.IsOpenAIOAuth() || account.IsShadow() || (!service.QualityAdmissionExclusiveActive(account) && !service.SharedPoolSharingAllowed(account)) {
		return nil
	}
	if _, shared := account.Extra[service.SharedPoolOwnerKey]; shared && !service.QualityAdmissionExclusiveActive(account) && !service.SharedPoolDispatchConsented(account) {
		return nil
	}
	rules, err := initialAdmissionRules(ctx, r.sql)
	if err != nil {
		return err
	}
	for _, rule := range rules {
		if !matchesInitialAdmission(rule, account.GroupIDs) || !service.QualityAdmissionSupportsNativeProbe(account, rule.ModelID) {
			continue
		}
		if err = validateInitialAdmissionGroup(ctx, r.sql, account, rule); err != nil {
			return err
		}
		if account.Extra == nil {
			account.Extra = map[string]any{}
		}
		account.Extra[service.QualityAdmissionPrecheckExtraKey] = service.QualityAdmissionPrecheck{
			RuleID: rule.ID, Generation: rule.Generation, OriginalGroupIDs: append([]int64(nil), account.GroupIDs...),
		}
		account.GroupIDs = []int64{rule.SourceGroupID}
		if id := service.QualityAdmissionPrivateGroupID(account); id > 0 {
			account.GroupIDs = append(account.GroupIDs, id)
		}
		return nil
	}
	return nil
}

func initialAdmissionRules(ctx context.Context, exec sqlExecutor) ([]service.QualityAdmissionPolicy, error) {
	rows, err := exec.QueryContext(ctx, `SELECT id,config FROM quality_admission_rules WHERE deleted_at IS NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rules := []service.QualityAdmissionPolicy{}
	for rows.Next() {
		var id int64
		var raw []byte
		if err = rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		var rule service.QualityAdmissionPolicy
		if err = json.Unmarshal(raw, &rule); err != nil {
			return nil, err
		}
		rule.ID = id
		rules = append(rules, rule)
	}
	return rules, rows.Err()
}

func matchesInitialAdmission(rule service.QualityAdmissionPolicy, groups []int64) bool {
	if !rule.Enabled || !rule.PrecheckEnabled || rule.SourceGroupID <= 0 || slices.Contains(groups, rule.SourceGroupID) {
		return false
	}
	return len(rule.MatchGroupIDs) == 0 || slices.ContainsFunc(groups, func(id int64) bool {
		return slices.Contains(rule.MatchGroupIDs, id)
	})
}

func validateInitialAdmissionGroup(ctx context.Context, exec sqlExecutor, account *service.Account, rule service.QualityAdmissionPolicy) error {
	rows, err := exec.QueryContext(ctx, `SELECT id,platform,status,subscription_type,is_exclusive,is_shared_pool,require_oauth_only
		FROM groups WHERE id=$1 AND deleted_at IS NULL AND exclusive_owner_user_id IS NULL`, rule.SourceGroupID)
	if err != nil {
		return err
	}
	group := &service.Group{}
	if !rows.Next() {
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		return infraerrors.BadRequest("QUALITY_ADMISSION_SOURCE", "质检待选分组不存在，请检查分流规则")
	}
	err = rows.Scan(&group.ID, &group.Platform, &group.Status, &group.SubscriptionType, &group.IsExclusive, &group.IsSharedPool, &group.RequireOAuthOnly)
	rows.Close()
	if err != nil {
		return err
	}
	valid := group.Platform == account.Platform && group.IsActive() && group.SubscriptionType == service.SubscriptionTypeStandard && service.ValidateSharedPoolGroup(group) == nil
	if _, shared := account.Extra[service.SharedPoolOwnerKey]; shared && valid && !service.QualityAdmissionExclusiveActive(account) {
		valid = sharedAccountDefaultGroupAllowed(group, account.Platform, account.Type, service.SharedPoolDispatchConsented(account))
		if !valid {
			valid, err = sharedAccountTierGroupAllowed(ctx, exec, account, group)
		}
	}
	if err != nil {
		return err
	}
	if !valid {
		return infraerrors.BadRequest("QUALITY_ADMISSION_SOURCE", "质检待选分组不可用或不满足账号共享池资格")
	}
	return nil
}

func admissionStatePatch(raw string, precheck *service.QualityAdmissionPrecheck) (string, error) {
	patch := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal([]byte(raw), &patch); err != nil {
			return "", err
		}
	}
	patch[service.QualityAdmissionPrecheckExtraKey] = precheck
	encoded, err := json.Marshal(patch)
	return string(encoded), err
}
