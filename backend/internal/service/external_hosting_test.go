package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExternalHostingConnectionPreservesLegacyVM(t *testing.T) {
	c := &VM2APIConnection{TenantUserID: "tenant"}
	require.NoError(t, normalizeExternalHostingConnection(c))
	require.Equal(t, ExternalHostingProviderVM2API, c.Provider)
	require.Equal(t, "docker", c.RuntimeType)
	c.RuntimeType = "other"
	require.Error(t, normalizeExternalHostingConnection(c))
}

func TestExternalHostingCPSDoesNotUseVMFieldsOrClient(t *testing.T) {
	c := &VM2APIConnection{Provider: " cps ", TenantUserID: "not-a-cps-tenant", ProxyID: "old-vm-proxy", RuntimeType: "kvm"}
	require.NoError(t, normalizeExternalHostingConnection(c))
	require.Equal(t, ExternalHostingProviderCPS, c.Provider)
	require.Empty(t, c.TenantUserID)
	require.Empty(t, c.ProxyID)
	require.Equal(t, "docker", c.RuntimeType)
	_, err := newVM2APIClient(c, vm2apiTestEncryptor{})
	require.Error(t, err)
	c.Provider = "unknown"
	require.Error(t, normalizeExternalHostingConnection(c))
}

func TestExternalHostingConnectionProviderIsImmutable(t *testing.T) {
	for _, provider := range []string{ExternalHostingProviderVM2API, ExternalHostingProviderCPS} {
		t.Run(provider, func(t *testing.T) {
			old := &VM2APIConnection{ID: "conn", BaseURL: "https://host.invalid", Provider: provider,
				TenantUserID: "tenant", RuntimeType: "docker", ManagementKeyCiphertext: "cipher:private", Enabled: true}
			repo := &vm2apiMemoryRepo{connection: old}
			service := NewVM2APIService(repo, vm2apiTestEncryptor{})
			next := *old
			if provider == ExternalHostingProviderVM2API {
				next.Provider = ExternalHostingProviderCPS
			} else {
				next.Provider = ExternalHostingProviderVM2API
			}
			require.Error(t, service.SaveConnection(context.Background(), &next))
			require.Same(t, old, repo.connection)
		})
	}
}

func TestExternalHostingCPSRetainsKeyWithLegacySaveAndRejectsClaude(t *testing.T) {
	old := &VM2APIConnection{ID: "cps", Provider: ExternalHostingProviderCPS, BaseURL: "https://cps.invalid",
		RuntimeType: "docker", ManagementKeyCiphertext: "cipher:private", Enabled: true}
	repo := &vm2apiMemoryRepo{connection: old}
	service := NewVM2APIService(repo, vm2apiTestEncryptor{})
	next := *old
	next.Provider, next.ManagementKeyCiphertext = "", ""
	require.NoError(t, service.SaveConnection(context.Background(), &next))
	require.Equal(t, ExternalHostingProviderCPS, next.Provider)
	require.Equal(t, "cipher:private", next.ManagementKeyCiphertext)
	account := vm2apiForwardTestAccount(PlatformAnthropic)
	require.Error(t, service.ValidateAccount(context.Background(), account))
	account.Platform = PlatformOpenAI
	require.NoError(t, service.ValidateAccount(context.Background(), account))
}

func TestExternalHostingCPSImportDefaultsKeepClaudeLocal(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled, settings.ExecutionMode, settings.VM2APIConnectionID = true, AccountExecutionModeVM2API, "cps"
	settings.CodexTicketEnabled = false
	admin, _ := accountImportDefaultTestService(t, settings)
	repo := &vm2apiMemoryRepo{connection: &VM2APIConnection{ID: "cps", Provider: ExternalHostingProviderCPS, Enabled: true}}
	admin.settingService.SetVM2APIService(NewVM2APIService(repo, vm2apiTestEncryptor{}))
	input := accountImportDefaultTestInput()
	input.Platform, input.Type = PlatformAnthropic, AccountTypeOAuth
	prepared, err := admin.applyAccountImportDefaults(context.Background(), input)
	require.NoError(t, err)
	require.False(t, (&Account{Extra: prepared.Extra}).IsVM2APIExecution())
	input.Platform = PlatformOpenAI
	prepared, err = admin.applyAccountImportDefaults(context.Background(), input)
	require.NoError(t, err)
	require.True(t, (&Account{Extra: prepared.Extra}).IsVM2APIExecution())
	require.Equal(t, "cps", prepared.Extra[VM2APIConnectionIDExtraKey])
}

func TestExternalHostingProviderMirrorCannotBeSetByAccountPayload(t *testing.T) {
	incoming := map[string]any{"vm2api_provider": "cps", "custom": "keep"}
	require.NotContains(t, preserveVM2APIManagedExtra(incoming, nil), "vm2api_provider")
	preserved := preserveVM2APIManagedExtra(incoming, map[string]any{"vm2api_provider": "vm2api"})
	require.Equal(t, "vm2api", preserved["vm2api_provider"])
	require.Equal(t, "keep", preserved["custom"])
}
