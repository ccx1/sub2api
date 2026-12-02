package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestSharedImportVM2APIRulesOverrideUserMode(t *testing.T) {
	defaults := &sharedAccountImportDefaults{ExecutionMode: "vm2api", VM2APIConnectionID: "primary", CodexTicketEnabled: true}
	for _, platform := range []string{service.PlatformOpenAI, service.PlatformAnthropic} {
		input := service.SharedPoolAccountInput{Platform: platform, Type: service.AccountTypeOAuth}
		applySharedAccountImportDefaults(&input, defaults, sharedImportDefaults{})
		require.Equal(t, "vm2api", *input.ExecutionMode)
		require.Equal(t, "primary", *input.VM2APIConnectionID)
		if platform == service.PlatformOpenAI {
			require.NotNil(t, input.CodexTicketEnabled)
			require.False(t, *input.CodexTicketEnabled)
		} else {
			require.Nil(t, input.CodexTicketEnabled)
		}
		input = service.SharedPoolAccountInput{Platform: platform, Type: service.AccountTypeOAuth, ExecutionMode: new("local")}
		applySharedAccountImportDefaults(&input, defaults, sharedImportDefaults{})
		require.Equal(t, "vm2api", *input.ExecutionMode)
		require.Equal(t, "primary", *input.VM2APIConnectionID)
	}
}

func TestSharedImportCPSDefaultsDoNotAssignClaudeOrAcceptUserVMOverride(t *testing.T) {
	defaults := &sharedAccountImportDefaults{ExecutionMode: "vm2api", VM2APIConnectionID: "cps", VM2APIProvider: service.ExternalHostingProviderCPS}
	for _, platform := range []string{service.PlatformOpenAI, service.PlatformAnthropic} {
		input := service.SharedPoolAccountInput{Platform: platform, Type: service.AccountTypeOAuth,
			ExecutionMode: new("vm2api"), VM2APIConnectionID: new("user-choice")}
		applySharedAccountImportDefaults(&input, defaults, sharedImportDefaults{})
		if platform == service.PlatformOpenAI {
			require.Equal(t, "cps", *input.VM2APIConnectionID)
			require.False(t, *input.CodexTicketEnabled)
		} else {
			require.Nil(t, input.ExecutionMode)
			require.Nil(t, input.VM2APIConnectionID)
		}
	}
}

func TestSharedImportVM2APIRulesOverrideFileAndBatch(t *testing.T) {
	entry := normalizeSharedImportEntry(map[string]any{"platform": "openai", "type": "oauth", "name": "test", "credentials": map[string]any{"access_token": "fixture"}, "extra": map[string]any{"execution_mode": "local"}}, sharedImportDefaults{ExecutionMode: new("vm2api"), VM2APIConnectionID: new("primary")}, 1, "source")
	require.Empty(t, entry.item.Message)
	require.Equal(t, "local", *entry.input.ExecutionMode)
	applySharedAccountImportDefaults(&entry.input, &sharedAccountImportDefaults{ExecutionMode: "vm2api", VM2APIConnectionID: "primary"}, sharedImportDefaults{ExecutionMode: new("vm2api")})
	require.Equal(t, "vm2api", *entry.input.ExecutionMode)
	require.Equal(t, "primary", *entry.input.VM2APIConnectionID)
}

func TestSharedImportVM2APIRulesClearIncompatibleLocalSettings(t *testing.T) {
	input := service.SharedPoolAccountInput{Platform: "openai", Type: "oauth", ProtectionEnabled: true,
		ExecutionMode: new("local"), VM2APIConnectionID: new("user-choice"), ProxyURL: new("http://proxy.invalid:8080"),
		CodexTicketEnabled: new(true), ExcelBPSEnabled: new(true), PrismBrowserEnabled: new(true),
		ExcelBPSOptions: &service.ExcelBPSOptions{}, PrismBrowserModels: new([]string{"gpt-6-sol"})}
	applySharedAccountImportDefaults(&input, &sharedAccountImportDefaults{ExecutionMode: "vm2api", VM2APIConnectionID: "primary"}, sharedImportDefaults{})
	require.Equal(t, "vm2api", *input.ExecutionMode)
	require.Equal(t, "primary", *input.VM2APIConnectionID)
	require.False(t, *input.CodexTicketEnabled)
	require.False(t, *input.ExcelBPSEnabled)
	require.False(t, *input.PrismBrowserEnabled)
	require.False(t, input.ProtectionEnabled)
	require.Nil(t, input.ExcelBPSOptions)
	require.Nil(t, input.PrismBrowserModels)
	require.Nil(t, input.ProxyURL)
}

func TestSharedImportVM2APIUnavailableRulesRejectUserSelection(t *testing.T) {
	for _, defaults := range []*sharedAccountImportDefaults{nil, {ExecutionMode: "local"}, {ExecutionMode: "vm2api", VM2APIConnectionID: "primary"}} {
		input := service.SharedPoolAccountInput{Platform: "gemini", Type: "oauth", ExecutionMode: new("vm2api"), VM2APIConnectionID: new("user-choice")}
		applySharedAccountImportDefaults(&input, defaults, sharedImportDefaults{ExecutionMode: new("vm2api")})
		require.Nil(t, input.ExecutionMode)
		require.Nil(t, input.VM2APIConnectionID)
	}
}

func TestSharedImportVM2APILocalRulesIgnoreUserVMChoice(t *testing.T) {
	for _, defaults := range []*sharedAccountImportDefaults{nil, {ExecutionMode: "local"}} {
		input := service.SharedPoolAccountInput{Platform: "openai", Type: "oauth", ExecutionMode: new("vm2api"), VM2APIConnectionID: new("user-choice")}
		applySharedAccountImportDefaults(&input, defaults, sharedImportDefaults{})
		if defaults == nil {
			require.Nil(t, input.ExecutionMode)
		} else {
			require.Equal(t, "local", *input.ExecutionMode)
		}
		require.Nil(t, input.VM2APIConnectionID)
	}
}
