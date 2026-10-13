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
	require.Error(t, ValidateAccountExecutionPolicy(a))
	a.Extra["codex_ticket_enabled"] = true
	require.False(t, OpenAICodexTicketAccountEnabled(a))
	require.Error(t, ValidateAccountExecutionPolicy(a))
	a.Status = StatusError
	require.False(t, a.IsSchedulable())
}

func TestVM2APIAccountPolicyRejectsUnavailableConnectionAndUnsafeExit(t *testing.T) {
	r := &vm2apiMemoryRepo{connection: &VM2APIConnection{ID: "conn", Enabled: true}, binding: &VM2APIAccountBinding{ObservedState: "ready"}}
	s := NewVM2APIService(r, vm2apiTestEncryptor{})
	a := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{AccountExecutionModeExtraKey: "vm2api", VM2APIConnectionIDExtraKey: "conn"}}
	require.NoError(t, s.ValidateAccount(context.Background(), a))
	r.connection.Enabled = false
	require.Error(t, s.ValidateAccount(context.Background(), a))
	r.connection.Enabled = true
	next := *a
	next.Extra = map[string]any{AccountExecutionModeExtraKey: "local"}
	require.Error(t, validateVM2APIExecutionChange(context.Background(), s, a, &next))
	next.Credentials = map[string]any{"access_token": "new-auth"}
	require.Error(t, validateVM2APIExecutionChange(context.Background(), s, a, &next))
	r.binding.ObservedState = "stopped"
	require.NoError(t, validateVM2APIExecutionChange(context.Background(), s, a, &next))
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
