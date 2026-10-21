package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAccountImportCPSModeDefaultsNeverOverrideExplicitAlternative(t *testing.T) {
	for _, key := range []string{excelBPSExtraKey, PrismBrowserEnabledKey} {
		t.Run(key, func(t *testing.T) {
			settings := cpsImportRuntimeSettings()
			svc, repo := accountImportDefaultTestService(t, settings)
			input := accountImportDefaultTestInput()
			input.Type = AccountTypeOAuth
			input.Credentials["plan_type"] = "pro"
			input.Extra = map[string]any{key: true}
			account := cpsImportRuntimeCreate(t, svc, repo, input)
			require.False(t, account.IsOpenAICPSModeEnabled())
			require.Equal(t, true, account.Extra[key])
			require.NotContains(t, account.Extra, OpenAICPSEnabledExtraKey)
			require.Equal(t, true, account.Extra[OpenAICPSTicketEnabledExtraKey], "偏好仍独立继承，不能启用 CPS")
			require.NoError(t, ValidateOpenAICPSAccount(account))
		})
	}
}

func TestAccountImportExplicitCPSNeverEnablesAlternativeDefaults(t *testing.T) {
	for _, key := range []string{excelBPSExtraKey, PrismBrowserEnabledKey} {
		t.Run(key, func(t *testing.T) {
			settings := DefaultAccountImportSettings()
			settings.Enabled = true
			if key == excelBPSExtraKey {
				settings.ExcelBPSEnabled = true
			} else {
				settings.Extra[PrismBrowserEnabledKey] = true
			}
			svc, repo := accountImportDefaultTestService(t, settings)
			input := accountImportDefaultTestInput()
			input.Type = AccountTypeOAuth
			input.Credentials["plan_type"] = "pro"
			input.Extra = map[string]any{OpenAICPSEnabledExtraKey: true}
			account := cpsImportRuntimeCreate(t, svc, repo, input)
			require.True(t, account.IsOpenAICPSModeEnabled())
			require.NotContains(t, account.Extra, key)
			require.NoError(t, ValidateOpenAICPSAccount(account))
		})
	}
}

func TestAccountImportExplicitConflictingModesStillRejectBeforeWrite(t *testing.T) {
	for _, key := range []string{excelBPSExtraKey, PrismBrowserEnabledKey} {
		t.Run(key, func(t *testing.T) {
			svc, repo := accountImportDefaultTestService(t, DefaultAccountImportSettings())
			input := accountImportDefaultTestInput()
			input.Type = AccountTypeOAuth
			input.Credentials["plan_type"] = "pro"
			input.Extra = map[string]any{OpenAICPSEnabledExtraKey: true, key: true}
			_, err := svc.CreateAccount(context.Background(), input)
			require.Error(t, err)
			require.Nil(t, repo.created)
		})
	}
}
