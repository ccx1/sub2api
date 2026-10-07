package service

import (
	"context"
	"encoding/json"
	"maps"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

func prepareAccountAdmission(ctx context.Context, repository any, account *Account) error {
	if account == nil {
		return nil
	}
	// 导入内容不能指定自动分流所有权；原去向只采用服务端入组规则的结果。
	account.Extra = maps.Clone(account.Extra)
	delete(account.Extra, QualityAdmissionPrecheckExtraKey)
	if preparer, ok := repository.(QualityAdmissionPreparer); ok {
		return preparer.PrepareQualityAdmission(ctx, account)
	}
	return nil
}

func createAccountAdmission(ctx context.Context, repository any, account *Account) (bool, error) {
	if qualityAdmissionPrecheckFromAccount(account) == nil {
		return false, nil
	}
	creator, ok := repository.(interface {
		CreateWithAccountGroups(context.Context, *Account, []AccountGroup) error
	})
	if !ok {
		return true, infraerrors.ServiceUnavailable("QUALITY_ADMISSION_ATOMIC_CREATE", "前置质检需要原子创建账号及分组")
	}
	groups := make([]AccountGroup, 0, len(account.GroupIDs))
	for _, id := range account.GroupIDs {
		groups = append(groups, AccountGroup{GroupID: id, Priority: account.Priority})
	}
	return true, creator.CreateWithAccountGroups(ctx, account, groups)
}

func qualityAdmissionPrecheckFromAccount(account *Account) *QualityAdmissionPrecheck {
	if account == nil || account.Extra == nil {
		return nil
	}
	raw, err := json.Marshal(account.Extra[QualityAdmissionPrecheckExtraKey])
	if err != nil {
		return nil
	}
	var precheck QualityAdmissionPrecheck
	if json.Unmarshal(raw, &precheck) != nil || precheck.RuleID <= 0 {
		return nil
	}
	return &precheck
}

// 首次启用也先计算正常入组结果，再在内存副本上应用前置质检。
func (s *SharedPoolService) prepareSharedAdmissionState(ctx context.Context, account *Account, state *SharedPoolAccountState, groupIDs []int64) ([]int64, error) {
	copy := *account
	copy.Extra = maps.Clone(account.Extra)
	if copy.Extra == nil {
		copy.Extra = map[string]any{}
	}
	copy.Extra[SharedPoolEnabledKey] = true
	copy.Extra[SharedPoolDispatchConsentKey] = true
	if state.AdminDisabled != nil {
		copy.Extra[SharedPoolAdminDisabledKey] = *state.AdminDisabled
	}
	copy.GroupIDs = append([]int64(nil), groupIDs...)
	if err := prepareAccountAdmission(ctx, s.accounts, &copy); err != nil {
		return nil, err
	}
	state.AdmissionPrecheck = qualityAdmissionPrecheckFromAccount(&copy)
	return copy.GroupIDs, nil
}
