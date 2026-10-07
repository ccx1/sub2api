//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type initialAdmissionAccounts struct {
	AccountRepository
	account *Account
	seen    []int64
}

func (r *initialAdmissionAccounts) GetByID(context.Context, int64) (*Account, error) {
	return r.account, nil
}
func (r *initialAdmissionAccounts) PrepareQualityAdmission(_ context.Context, a *Account) error {
	if !SharedPoolSharingAllowed(a) {
		return nil
	}
	r.seen = append([]int64(nil), a.GroupIDs...)
	if a.Extra == nil {
		a.Extra = map[string]any{}
	}
	a.Extra[QualityAdmissionPrecheckExtraKey] = QualityAdmissionPrecheck{RuleID: 9, Generation: 2, OriginalGroupIDs: append([]int64(nil), a.GroupIDs...)}
	a.GroupIDs = []int64{30}
	return nil
}

func TestAdmissionPrecheckIgnoresImportedOwnershipAndPreservesOtherExtra(t *testing.T) {
	a := &Account{GroupIDs: []int64{11}, Extra: map[string]any{"local": true, QualityAdmissionPrecheckExtraKey: map[string]any{"rule_id": 888}}}
	original := a.Extra
	require.NoError(t, prepareAccountAdmission(context.Background(), &initialAdmissionAccounts{}, a))
	require.EqualValues(t, 9, qualityAdmissionPrecheckFromAccount(a).RuleID)
	require.Equal(t, []int64{11}, qualityAdmissionPrecheckFromAccount(a).OriginalGroupIDs)
	require.Equal(t, []int64{30}, a.GroupIDs)
	require.EqualValues(t, 888, original[QualityAdmissionPrecheckExtraKey].(map[string]any)["rule_id"])
	require.Equal(t, true, a.Extra["local"])
}

func TestSharedAdmissionFirstEnableRetainsTierPolicyAndPendingRouting(t *testing.T) {
	for _, admin := range []bool{false, true} {
		t.Run(map[bool]string{false: "owner first enable", true: "admin first enable"}[admin], func(t *testing.T) {
			a := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"plan_type": "pro"}, Extra: map[string]any{SharedPoolOwnerKey: 7, SharedPoolEnabledKey: false, SharedPoolDispatchConsentKey: true}}
			accounts := &initialAdmissionAccounts{account: a}
			if admin {
				s, repo := sharedAdminStateService(a)
				s.accounts = accounts
				require.NoError(t, s.AdminSetAccountState(context.Background(), 1, SharedPoolAccountState{Enabled: new(true)}))
				require.Equal(t, []int64{30}, repo.state.DefaultGroupIDs)
				require.Equal(t, []int64{11}, repo.state.AdmissionPrecheck.OriginalGroupIDs)
				require.Equal(t, []int64{11}, repo.cfg.SubscriptionGroupIDs[PlatformOpenAI]["pro"])
			} else {
				repo := &sharedTierSettingsRepo{cfg: &SharedPoolSettings{DefaultGroupIDs: SharedPoolDefaultGroupIDs{PlatformOpenAI: {10}}, SubscriptionGroupIDs: SharedPoolSubscriptionGroupIDs{PlatformOpenAI: {"pro": {11}}}}}
				repo.record = SharedPoolAccountRecord{AccountID: 1, OwnerUserID: 7}
				s := &SharedPoolService{repo: repo, accounts: accounts, groups: sharedTierGroups{items: map[int64]*Group{10: sharedTierGroup(10, PlatformOpenAI), 11: sharedTierGroup(11, PlatformOpenAI)}}}
				require.NoError(t, s.SetEnabled(context.Background(), 7, 1, true, nil))
				require.Equal(t, []int64{30}, *repo.state.GroupIDs)
				require.Equal(t, []int64{11}, repo.state.AdmissionPrecheck.OriginalGroupIDs)
				require.Equal(t, []int64{10}, repo.cfg.DefaultGroupIDs[PlatformOpenAI])
			}
			require.Equal(t, []int64{11}, accounts.seen)
			require.Empty(t, a.GroupIDs)
			require.NotContains(t, a.Extra, QualityAdmissionPrecheckExtraKey)
			require.Equal(t, false, a.Extra[SharedPoolEnabledKey])
		})
	}
}

func TestSharedAdmissionAdminUnblocksAndEnablesWithEffectiveState(t *testing.T) {
	a := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth,
		Credentials: map[string]any{"plan_type": "pro"}, Extra: map[string]any{
			SharedPoolOwnerKey: 7, SharedPoolEnabledKey: false, SharedPoolAdminDisabledKey: true,
			SharedPoolDispatchConsentKey: true,
		}}
	s, repo := sharedAdminStateService(a)
	repo.record.AdminDisabled = true
	accounts := &initialAdmissionAccounts{account: a}
	s.accounts = accounts
	err := s.AdminSetAccountState(context.Background(), 1, SharedPoolAccountState{Enabled: new(true), AdminDisabled: new(false)})
	require.NoError(t, err)
	require.Equal(t, []int64{30}, repo.state.DefaultGroupIDs)
	require.Equal(t, []int64{11}, repo.state.AdmissionPrecheck.OriginalGroupIDs)
	require.Equal(t, true, a.Extra[SharedPoolAdminDisabledKey], "不修改缓存账号快照")
}

type admissionAtomicCreator struct{ groups []AccountGroup }

func (c *admissionAtomicCreator) CreateWithAccountGroups(_ context.Context, a *Account, groups []AccountGroup) error {
	c.groups = groups
	a.ID = 42
	return nil
}

func TestAdmissionPrecheckRequiresAtomicAccountAndGroupCreate(t *testing.T) {
	a := &Account{GroupIDs: []int64{30}, Priority: 19, Extra: map[string]any{QualityAdmissionPrecheckExtraKey: QualityAdmissionPrecheck{RuleID: 9}}}
	created, err := createAccountAdmission(context.Background(), struct{}{}, a)
	require.True(t, created)
	require.Error(t, err, "不能退回非原子创建路径")
	creator := &admissionAtomicCreator{}
	created, err = createAccountAdmission(context.Background(), creator, a)
	require.NoError(t, err)
	require.True(t, created)
	require.EqualValues(t, 42, a.ID)
	require.Equal(t, []AccountGroup{{GroupID: 30, Priority: 19}}, creator.groups)
	delete(a.Extra, QualityAdmissionPrecheckExtraKey)
	created, err = createAccountAdmission(context.Background(), struct{}{}, a)
	require.NoError(t, err)
	require.False(t, created, "普通账号继续原创建路径")
}
