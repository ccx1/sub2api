//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestVM2APIExclusiveBusinessAndQualityIncludePlatformProxy(t *testing.T) {
	ctx, base, _ := sharedAdmissionFixture()
	owner := int64(7)
	base.group.ExclusiveOwnerUserID = &owner
	base.account.GroupIDs = []int64{base.group.ID}
	base.account.Status, base.account.Schedulable = StatusActive, true
	base.account.ProxyID = nil
	base.account.Extra = map[string]any{SharedPoolOwnerKey: owner, ExclusiveModeKey: true,
		ExclusiveActiveKey: true, ExclusiveGroupIDKey: base.group.ID, ExclusiveWithProxyKey: false,
		ExclusiveExpiresAtKey:        time.Now().Add(time.Hour).Format(time.RFC3339Nano),
		AccountExecutionModeExtraKey: "vm2api", "vm2api_state": "ready"}
	state := &ExclusiveAccountState{Selected: true, Active: true, Usable: true, OwnerActive: true,
		OwnerUserID: owner, GroupID: base.group.ID, WithProxy: false, ExpiresAt: new(time.Now().Add(time.Hour))}
	r := &exclusiveAdmissionRepo{sharedAdmissionRepository: base, state: state}
	denied, reason := exclusiveBusinessAdmission(ctx, base.account, r)
	require.False(t, denied, reason)
	require.True(t, qualityAdmissionExclusiveLatest(ctx, r, base.account))
	require.ErrorIs(t, ValidateExclusiveAstraDonor(ctx, r, base.account), ErrAstraDonorUnavailable)
	base.account.Extra[AccountExecutionModeExtraKey] = "local"
	// 切回本地时调度镜像由触发器降级；这里模拟残留 VM 已确认停止，只验证本地代理权益要求。
	base.account.Extra[VM2APIStateExtraKey] = "stopped"
	denied, reason = exclusiveBusinessAdmission(ctx, base.account, r)
	require.True(t, denied)
	require.Equal(t, "exclusive_proxy_required", reason)
	base.account.Extra[AccountExecutionModeExtraKey] = "vm2api"
	base.account.Extra[VM2APIStateExtraKey] = "ready"
	state.Active = false
	denied, _ = exclusiveBusinessAdmission(ctx, base.account, r)
	require.True(t, denied, "VM 不能绕过撤销或到期权益")
	require.False(t, qualityAdmissionExclusiveLatest(ctx, r, base.account))
}

func TestVM2APIExistingExclusiveCanChangeExecutionWithoutProxyGrant(t *testing.T) {
	r := &vm2apiMemoryRepo{connection: &VM2APIConnection{ID: "conn", Enabled: true}}
	runtime := NewVM2APIService(r, vm2apiTestEncryptor{})
	current := exclusiveQualityAccount()
	current.Extra[ExclusiveWithProxyKey] = false
	next := *current
	next.Extra = map[string]any{ExclusiveModeKey: true, ExclusiveActiveKey: true, ExclusiveWithProxyKey: false,
		ExclusiveExpiresAtKey:        time.Now().Add(time.Hour).Format(time.RFC3339Nano),
		AccountExecutionModeExtraKey: "vm2api", VM2APIConnectionIDExtraKey: "conn"}
	require.NoError(t, validateVM2APIExecutionChange(context.Background(), runtime, current, &next))
	require.False(t, next.Extra[ExclusiveWithProxyKey].(bool), "保留原码权益以便退出 VM 恢复")
}

func TestVM2APISharedProxyClearWithoutModePreservesDirectExecution(t *testing.T) {
	s, r, _ := sharedDailyCooldownFixture()
	r.accounts.account = &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth,
		Extra: map[string]any{AccountExecutionModeExtraKey: "vm2api", VM2APIConnectionIDExtraKey: "conn"}}
	r.record = SharedPoolAccountRecord{AccountID: 1, OwnerUserID: 7}
	_, err := s.Update(context.Background(), 7, 1, SharedPoolAccountInput{Name: "hosted", Platform: PlatformOpenAI,
		Type: AccountTypeOAuth, Concurrency: 2, ProxyURL: new("")})
	require.NoError(t, err)
	require.True(t, r.last.ProxyChanged)
	require.Nil(t, r.last.ProxyID)
	require.Equal(t, "direct", r.last.ExecutionExtra[ProxyModeExtraKey])
}

type vm2apiExitProxyRepo struct{ sharedPoolRepoStub }

func (r *vm2apiExitProxyRepo) CreateSharedProxy(context.Context, int64, *Proxy, string) (*Proxy, error) {
	return nil, errors.New("proxy persistence reached")
}

func TestVM2APISharedExitCannotBypassImportRulesWithProxyAndCredentials(t *testing.T) {
	a := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth,
		Extra: map[string]any{AccountExecutionModeExtraKey: "vm2api", VM2APIConnectionIDExtraKey: "conn"}}
	r := &vm2apiExitProxyRepo{sharedPoolRepoStub{record: SharedPoolAccountRecord{AccountID: 1, OwnerUserID: 7}}}
	settings := &SettingService{}
	settings.SetVM2APIService(NewVM2APIService(&vm2apiMemoryRepo{binding: &VM2APIAccountBinding{ObservedState: "stopped"}}, vm2apiTestEncryptor{}))
	s := &SharedPoolService{repo: r, accounts: sharedPoolAccountRepoStub{account: a}, admin: &adminServiceImpl{settingService: settings}}
	_, err := s.Update(context.Background(), 7, 1, SharedPoolAccountInput{Name: "local", Platform: PlatformOpenAI,
		Type: AccountTypeOAuth, Concurrency: 2, ExecutionMode: new("local"), ProxyURL: new("http://203.0.113.1:3128"),
		Credentials: map[string]any{"access_token": "reauthorized"}})
	require.ErrorContains(t, err, "SHARED_EXECUTION_ADMIN_ONLY")
	require.Zero(t, r.updateCalls)
}
