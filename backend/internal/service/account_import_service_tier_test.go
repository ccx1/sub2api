package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAccountImportServiceTierSettingsRoundTrip(t *testing.T) {
	for _, value := range []any{nil, false, true} {
		settings := DefaultAccountImportSettings()
		if value != nil {
			settings.Extra[OpenAIIgnoreDefaultServiceTierDowngradeExtraKey] = value
		}
		svc, repo := accountImportSettingsService(t, DefaultAccountImportSettings())
		saved, err := svc.UpdateAccountImportSettings(t.Context(), settings)
		require.NoError(t, err)
		reread, err := svc.GetAccountImportSettings(t.Context())
		require.NoError(t, err)
		require.Equal(t, saved, reread)
		require.Equal(t, 1, repo.writes)
		require.Equal(t, value, reread.Extra[OpenAIIgnoreDefaultServiceTierDowngradeExtraKey])
	}
	for _, value := range []any{"true", 1, nil} {
		settings := DefaultAccountImportSettings()
		settings.Extra[OpenAIIgnoreDefaultServiceTierDowngradeExtraKey] = value
		svc, repo := accountImportSettingsService(t, DefaultAccountImportSettings())
		_, err := svc.UpdateAccountImportSettings(t.Context(), settings)
		require.Error(t, err)
		require.Zero(t, repo.writes)
	}
}

func TestAccountImportServiceTierActualCreateAndRuntime(t *testing.T) {
	for _, tc := range []struct {
		name, platform, accountType, endpoint string
		defaultValue, explicitValue           any
		skip, want                            bool
	}{
		{"inherit enabled", PlatformOpenAI, AccountTypeAPIKey, "https://relay.example/v1", true, nil, false, true},
		{"explicit false wins", PlatformOpenAI, AccountTypeAPIKey, "https://relay.example/v1", true, false, false, false},
		{"explicit true wins", PlatformOpenAI, AccountTypeAPIKey, "https://relay.example/v1", false, true, false, true},
		{"disabled default", PlatformOpenAI, AccountTypeAPIKey, "https://relay.example/v1", false, nil, false, false},
		{"old missing default", PlatformOpenAI, AccountTypeAPIKey, "https://relay.example/v1", nil, nil, false, false},
		{"official endpoint excluded", PlatformOpenAI, AccountTypeAPIKey, "https://api.openai.com/v1", true, nil, false, false},
		{"empty endpoint excluded", PlatformOpenAI, AccountTypeAPIKey, "", true, nil, false, false},
		{"other platform excluded", PlatformAnthropic, AccountTypeAPIKey, "https://relay.example/v1", true, nil, false, false},
		{"oauth excluded", PlatformOpenAI, AccountTypeOAuth, "https://relay.example/v1", true, nil, false, false},
		{"skip defaults", PlatformOpenAI, AccountTypeAPIKey, "https://relay.example/v1", true, nil, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := DefaultAccountImportSettings()
			settings.Enabled = true
			if tc.defaultValue != nil {
				settings.Extra[OpenAIIgnoreDefaultServiceTierDowngradeExtraKey] = tc.defaultValue
			}
			svc, repo := accountImportDefaultTestService(t, settings)
			input := accountImportDefaultTestInput()
			input.Platform, input.Type, input.SkipImportDefaults = tc.platform, tc.accountType, tc.skip
			input.Credentials["base_url"] = tc.endpoint
			if tc.explicitValue != nil {
				input.Extra = map[string]any{OpenAIIgnoreDefaultServiceTierDowngradeExtraKey: tc.explicitValue}
			}
			account, err := svc.CreateAccount(t.Context(), input)
			require.NoError(t, err)
			require.Same(t, account, repo.created)
			require.Equal(t, tc.want, account.Extra[OpenAIIgnoreDefaultServiceTierDowngradeExtraKey] == true)
			if tc.accountType == AccountTypeAPIKey {
				require.Equal(t, tc.want, account.IgnoresOpenAIDefaultServiceTierDowngrade())
			}
			require.Equal(t, tc.explicitValue, input.Extra[OpenAIIgnoreDefaultServiceTierDowngradeExtraKey])
		})
	}
}

func TestAccountImportServiceTierExplicitInvalidEndpointRejected(t *testing.T) {
	svc, repo := accountImportDefaultTestService(t, DefaultAccountImportSettings())
	input := accountImportDefaultTestInput()
	input.Platform, input.Type = PlatformOpenAI, AccountTypeAPIKey
	input.Credentials["base_url"] = "https://api.openai.com/v1"
	input.Extra = map[string]any{OpenAIIgnoreDefaultServiceTierDowngradeExtraKey: true}
	_, err := svc.CreateAccount(t.Context(), input)
	require.Error(t, err)
	require.Nil(t, repo.created)
}
