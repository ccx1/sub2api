package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAccountExecutionPolicyModesAndEligibility(t *testing.T) {
	require.Equal(t, AccountExecutionModeLocal, (*Account)(nil).ExecutionMode())
	for _, platform := range []string{PlatformOpenAI, PlatformAnthropic} {
		for _, kind := range []string{AccountTypeOAuth, AccountTypeSetupToken} {
			account := &Account{Platform: platform, Type: kind, Extra: map[string]any{
				AccountExecutionModeExtraKey: " VM2API ", VM2APIConnectionIDExtraKey: " primary ",
			}}
			require.NoError(t, ValidateAccountExecutionPolicy(account))
			require.True(t, account.IsVM2APIExecution())
			require.Equal(t, "primary", account.Extra[VM2APIConnectionIDExtraKey])
		}
	}
	for _, account := range []*Account{
		{Platform: PlatformGemini, Type: AccountTypeOAuth},
		{Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
		{Platform: PlatformOpenAI, Type: AccountTypeOAuth, ParentAccountID: new(int64(1))},
	} {
		account.Extra = map[string]any{AccountExecutionModeExtraKey: AccountExecutionModeVM2API, VM2APIConnectionIDExtraKey: "primary"}
		require.Error(t, ValidateAccountExecutionPolicy(account))
	}
}

func TestAccountExecutionPolicyRejectsConflictsAndMalformedModes(t *testing.T) {
	for _, key := range vm2APILocalExecutionKeys {
		account := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{
			AccountExecutionModeExtraKey: AccountExecutionModeVM2API, VM2APIConnectionIDExtraKey: "primary", key: true,
		}}
		require.Error(t, ValidateAccountExecutionPolicy(account), key)
		account.Extra[key] = false
		require.NoError(t, ValidateAccountExecutionPolicy(account), key)
	}
	for _, extra := range []map[string]any{
		{AccountExecutionModeExtraKey: true}, {AccountExecutionModeExtraKey: "unknown"},
		{AccountExecutionModeExtraKey: "vm2api"},
		{AccountExecutionModeExtraKey: "vm2api", VM2APIConnectionIDExtraKey: 1},
	} {
		require.Error(t, ValidateAccountExecutionPolicy(&Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: extra}))
	}
	require.NoError(t, ValidateAccountExecutionPolicy(&Account{Extra: map[string]any{
		AccountExecutionModeExtraKey: AccountExecutionModeLocal, VM2APIConnectionIDExtraKey: "",
	}}), "选择本地时允许清空无效连接")
}

func TestVM2APIImportDefaultsRespectExplicitAccountStrategies(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled, settings.ExecutionMode, settings.VM2APIConnectionID = true, AccountExecutionModeVM2API, "primary"
	settings.CodexTicketEnabled = false
	for _, test := range []struct {
		name      string
		extra     map[string]any
		wantVM    bool
		wantError bool
	}{
		{"inherit", nil, true, false},
		{"explicit_local", map[string]any{AccountExecutionModeExtraKey: AccountExecutionModeLocal}, false, false},
		{"retired_mode_ignored", map[string]any{"openai_cps_enabled": true}, true, false},
		{"retired_mode_with_vm", map[string]any{AccountExecutionModeExtraKey: AccountExecutionModeVM2API, "openai_cps_enabled": true}, true, false},
		{"explicit_connection", map[string]any{AccountExecutionModeExtraKey: AccountExecutionModeVM2API, VM2APIConnectionIDExtraKey: "other"}, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			svc, _ := accountImportDefaultTestService(t, settings)
			input := accountImportDefaultTestInput()
			input.Extra = test.extra
			prepared, err := svc.applyAccountImportDefaults(context.Background(), input)
			if test.wantError {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, test.wantVM, (&Account{Extra: prepared.Extra}).IsVM2APIExecution())
			if test.wantVM {
				require.Equal(t, new(false), prepared.CodexTicketEnabled)
				require.False(t, hasLocalExecutionStrategy(prepared.Extra))
				require.Nil(t, prepared.ProtectionEnabled)
				if test.name == "explicit_connection" {
					require.Equal(t, "other", prepared.Extra[VM2APIConnectionIDExtraKey])
				}
			}
			require.Equal(t, test.extra, input.Extra)
		})
	}
}

func TestVM2APIImportSettingsRejectConflictingDefaults(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.ExecutionMode, settings.VM2APIConnectionID = AccountExecutionModeVM2API, "primary"
	require.Error(t, normalizeAccountImportSettings(&settings), "原打票默认不可同时启用")
	settings.CodexTicketEnabled = false
	require.NoError(t, normalizeAccountImportSettings(&settings))
	settings.ExcelBPSEnabled = true
	require.Error(t, normalizeAccountImportSettings(&settings))
	settings.ExcelBPSEnabled = false
	settings.Extra["openai_cps_enabled"] = true
	require.NoError(t, normalizeAccountImportSettings(&settings))
	require.NotContains(t, settings.Extra, "openai_cps_enabled")
	settings.Extra = nil
	settings.VM2APIConnectionID = ""
	require.Error(t, normalizeAccountImportSettings(&settings))
}

func TestVM2APIExplicitImportSkipsLocalDefaults(t *testing.T) {
	svc, _ := accountImportDefaultTestService(t, DefaultAccountImportSettings())
	input := accountImportDefaultTestInput()
	input.SkipImportDefaults = true
	input.Extra = map[string]any{AccountExecutionModeExtraKey: AccountExecutionModeVM2API, VM2APIConnectionIDExtraKey: "primary"}
	prepared, err := svc.applyAccountImportDefaults(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, new(false), prepared.CodexTicketEnabled)
	require.False(t, hasLocalExecutionStrategy(prepared.Extra))
	require.NotContains(t, input.Extra, OpenAICodexTicketEnabledExtraKey)
}

func TestVM2APIImportDefaultPreservesUnsupportedPlatforms(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled, settings.ExecutionMode, settings.VM2APIConnectionID = true, AccountExecutionModeVM2API, "primary"
	settings.CodexTicketEnabled = false
	svc, _ := accountImportDefaultTestService(t, settings)
	input := accountImportDefaultTestInput()
	input.Platform = PlatformGemini
	prepared, err := svc.applyAccountImportDefaults(context.Background(), input)
	require.NoError(t, err)
	require.False(t, (&Account{Extra: prepared.Extra}).IsVM2APIExecution())
	require.NotContains(t, prepared.Extra, VM2APIConnectionIDExtraKey)
	input.Extra = map[string]any{AccountExecutionModeExtraKey: AccountExecutionModeVM2API}
	_, err = svc.applyAccountImportDefaults(context.Background(), input)
	require.Error(t, err, "显式 VM 请求不能在不支持平台静默降级")
}

func TestVM2APIImportSettingsRoundTripAndLegacyDefault(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.ExecutionMode, settings.VM2APIConnectionID = AccountExecutionModeVM2API, " primary "
	settings.CodexTicketEnabled = false
	svc, repo := accountImportSettingsService(t, DefaultAccountImportSettings())
	saved, err := svc.UpdateAccountImportSettings(context.Background(), settings)
	require.NoError(t, err)
	require.Equal(t, "primary", saved.VM2APIConnectionID)
	reread, err := svc.GetAccountImportSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, *saved, *reread)
	repo.raw = `{"enabled":false,"protection_enabled":true,"codex_ticket_enabled":true,"proxy_mode":"preserve","extra":{}}`
	reread, err = svc.GetAccountImportSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, AccountExecutionModeLocal, reread.ExecutionMode)
}
