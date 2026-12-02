package service

import (
	"context"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestVM2APIAccountUsesBindingStateWithoutOAuth(t *testing.T) {
	a := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Extra: map[string]any{AccountExecutionModeExtraKey: "vm2api", VM2APIConnectionIDExtraKey: "conn"}}
	require.False(t, a.IsSchedulable())
	a.Extra["vm2api_state"] = "ready"
	require.True(t, a.IsSchedulable())
	a.Extra["openai_cps_enabled"] = true
	require.NoError(t, ValidateAccountExecutionPolicy(a))
	a.Extra["codex_ticket_enabled"] = true
	require.False(t, OpenAICodexTicketAccountEnabled(a))
	require.Error(t, ValidateAccountExecutionPolicy(a))
	a.Status = StatusError
	require.False(t, a.IsSchedulable())
}

func TestVM2APIAccountPolicyRejectsUnavailableConnectionAndAllowsExit(t *testing.T) {
	r := &vm2apiMemoryRepo{connection: &VM2APIConnection{ID: "conn", Enabled: true}, binding: &VM2APIAccountBinding{ObservedState: "ready"}}
	s := NewVM2APIService(r, vm2apiTestEncryptor{})
	a := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{AccountExecutionModeExtraKey: "vm2api", VM2APIConnectionIDExtraKey: "conn"}}
	require.NoError(t, s.ValidateAccount(context.Background(), a))
	r.connection.Enabled = false
	require.Error(t, s.ValidateAccount(context.Background(), a))
	r.connection.Enabled = true
	next := *a
	next.Extra = map[string]any{AccountExecutionModeExtraKey: "local"}
	// 管理端可以先切回本地、再重新授权：VM 停止由后台完成，本地执行由调度闸门等待。
	require.NoError(t, validateVM2APIExecutionChange(context.Background(), s, a, &next))
	// 共享池没有重新授权入口，仍需同一次提交新凭证，但不再要求先等 VM 停止。
	require.Error(t, validateVM2APIExecutionChangeWithPolicy(context.Background(), s, a, &next, true))
	next.Credentials = map[string]any{"access_token": "new-auth"}
	require.NoError(t, validateVM2APIExecutionChangeWithPolicy(context.Background(), s, a, &next, true))
}

func TestVM2APILocalExecutionWaitsForVMStop(t *testing.T) {
	a := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
		Credentials: map[string]any{"access_token": "local"}, Extra: map[string]any{AccountExecutionModeExtraKey: "local"}}
	require.True(t, a.IsSchedulable(), "从未托管过的本地账号不受影响")
	for _, state := range []string{"pending", "retrying", "error", "ready"} {
		a.Extra[VM2APIStateExtraKey] = state
		require.False(t, a.IsSchedulable(), state)
	}
	for _, state := range []string{"stopped", "deleted", ""} {
		a.Extra[VM2APIStateExtraKey] = state
		require.True(t, a.IsSchedulable(), state)
	}
	a.Extra[AccountExecutionModeExtraKey] = "vm2api"
	a.Extra[VM2APIStateExtraKey] = "stopped"
	require.False(t, a.IsSchedulable(), "VM 模式只认已核验的 ready")
}

func TestVM2APIPartialExtraKeepsExecutionMode(t *testing.T) {
	current := map[string]any{AccountExecutionModeExtraKey: "vm2api", VM2APIConnectionIDExtraKey: "conn", VM2APIStateExtraKey: "ready"}
	// 重新授权只提交身份字段，不能顺带把账号切回本地。
	out := preserveVM2APIManagedExtra(map[string]any{"email": "a@example.com"}, current)
	require.Equal(t, "vm2api", out[AccountExecutionModeExtraKey])
	require.Equal(t, "conn", out[VM2APIConnectionIDExtraKey])
	require.Equal(t, "ready", out[VM2APIStateExtraKey])
	// 显式切换仍然生效，客户端也不能伪造调度镜像。
	out = preserveVM2APIManagedExtra(map[string]any{AccountExecutionModeExtraKey: "local", VM2APIConnectionIDExtraKey: "", VM2APIStateExtraKey: "deleted"}, current)
	require.Equal(t, "local", out[AccountExecutionModeExtraKey])
	require.Equal(t, "", out[VM2APIConnectionIDExtraKey])
	require.Equal(t, "ready", out[VM2APIStateExtraKey])
	require.Empty(t, preserveVM2APIManagedExtra(nil, nil))
}

func TestVM2APIAccountConnectionChangeRequiresNewAuthorization(t *testing.T) {
	r := &vm2apiMemoryRepo{connection: &VM2APIConnection{ID: "new", Enabled: true}}
	s := NewVM2APIService(r, vm2apiTestEncryptor{})
	current := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{AccountExecutionModeExtraKey: "vm2api", VM2APIConnectionIDExtraKey: "old"}}
	next := *current
	next.Extra = map[string]any{AccountExecutionModeExtraKey: "vm2api", VM2APIConnectionIDExtraKey: "new"}
	require.Error(t, validateVM2APIExecutionChange(context.Background(), s, current, &next))
	next.Credentials = map[string]any{"access_token": "new-authorization"}
	require.NoError(t, validateVM2APIExecutionChange(context.Background(), s, current, &next))
}

func TestVM2APIAccountRejectsUnusedLocalProxy(t *testing.T) {
	r := &vm2apiMemoryRepo{connection: &VM2APIConnection{ID: "conn", Enabled: true}}
	s := NewVM2APIService(r, vm2apiTestEncryptor{})
	id := int64(7)
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, ProxyID: &id,
		Extra: map[string]any{AccountExecutionModeExtraKey: "vm2api", VM2APIConnectionIDExtraKey: "conn"}}
	require.Error(t, s.ValidateAccount(context.Background(), a))
	a.ProxyID = nil
	a.Extra[ProxyModeExtraKey] = ProxyModeRandom
	require.Error(t, s.ValidateAccount(context.Background(), a))
}
