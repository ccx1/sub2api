package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func retiredAccountExtraFixture() map[string]any {
	return map[string]any{
		"openai_cps_enabled": true, "openai_cps_ticket_enabled": false,
		"openai_cps_profile":      map[string]any{"mode": "custom"},
		"openai_cps_cookie_state": map[string]any{"cookie": "private-fixture"},
		"openai_cps_tls_strategy": "compat", "custom": "keep",
	}
}

func TestRetiredAccountExtraNeverEscapesOrReturnsThroughTicketMerge(t *testing.T) {
	extra := retiredAccountExtraFixture()
	require.Equal(t, map[string]any{"custom": "keep"}, RedactRetiredAccountExtra(extra))
	require.Contains(t, extra, "openai_cps_cookie_state")
	require.Equal(t, map[string]any{"custom": "keep"}, MergeOpenAICodexTicketExtra(extra, extra))
	require.Equal(t, map[string]any{"custom": "keep"}, RedactOpenAICodexTicketExtra(extra))
	DropRetiredAccountExtra(extra)
	require.Equal(t, map[string]any{"custom": "keep"}, extra)
}

func TestAccountImportRetiredSettingsDoNotBlockStoredDefaults(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled, settings.ExcelBPSEnabled = true, true
	settings.Extra = retiredAccountExtraFixture()
	delete(settings.Extra, "custom")
	settings.Extra["openai_cps_enabled"] = "obsolete-value"
	svc, _ := accountImportSettingsService(t, settings)
	loaded, err := svc.GetAccountImportSettings(t.Context())
	require.NoError(t, err)
	require.Empty(t, loaded.Extra)
	require.True(t, loaded.ExcelBPSEnabled)
	saved, err := svc.UpdateAccountImportSettings(t.Context(), settings)
	require.NoError(t, err)
	require.Empty(t, saved.Extra)
	require.Equal(t, "obsolete-value", settings.Extra["openai_cps_enabled"])
}

func TestAccountImportRetiredFlagDoesNotOverrideOrdinaryDefaults(t *testing.T) {
	for _, bps := range []bool{false, true} {
		settings := DefaultAccountImportSettings()
		settings.Enabled, settings.ExcelBPSEnabled = true, bps
		svc, repo := accountImportDefaultTestService(t, settings)
		input := accountImportDefaultTestInput()
		input.Type = AccountTypeOAuth
		input.Extra = retiredAccountExtraFixture()
		account, err := svc.CreateAccount(t.Context(), input)
		require.NoError(t, err)
		require.Same(t, account, repo.created)
		require.Equal(t, bps, account.Extra[excelBPSExtraKey] == true)
		require.Equal(t, bps, account.Extra[ExcelBPSAuthorizationPendingKey] == true)
		require.False(t, account.IsExcelBPSEnabled(), "缺独立 Excel 授权时继续使用原生路由")
		require.True(t, OpenAICodexTicketAccountEnabled(account), "待授权账号保留原生票据默认")
		for key := range account.Extra {
			require.False(t, IsRetiredAccountPrivateExtraKey(key), key)
		}
		require.Contains(t, input.Extra, "openai_cps_enabled")
	}
}

func TestRetiredAccountFlagsDoNotDisableOrdinaryRPMOrTickets(t *testing.T) {
	account := ticketTestAccount(41)
	account.Extra = retiredAccountExtraFixture()
	require.True(t, account.SupportsOpenAIRPMLimit())
	require.NoError(t, validateOpenAIRPMExtra(account, map[string]any{"base_rpm": 12}))
	require.True(t, OpenAICodexTicketAccountEnabled(account))
}
