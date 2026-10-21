package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAICPSAccountEligibility(t *testing.T) {
	for _, test := range []struct {
		name string
		edit func(*Account)
		want bool
	}{
		{"oauth", func(*Account) {}, true},
		{"setup_token", func(a *Account) { a.Type = AccountTypeSetupToken }, true},
		{"api_key", func(a *Account) { a.Type = AccountTypeAPIKey }, false},
		{"other_platform", func(a *Account) { a.Platform = PlatformAnthropic }, false},
		{"shadow", func(a *Account) { id := int64(9); a.ParentAccountID = &id }, false},
		{"pat", func(a *Account) { a.Credentials[openAIAuthModeCredentialKey] = OpenAIAuthModePersonalAccessToken }, false},
		{"legacy_pat", func(a *Account) { a.Credentials[openAIAuthModeLegacyCredentialKey] = OpenAIAuthModePersonalAccessToken }, false},
		{"agent", func(a *Account) { a.Credentials[openAIAuthModeCredentialKey] = OpenAIAuthModeAgentIdentity }, false},
		{"setup_agent", func(a *Account) {
			a.Type = AccountTypeSetupToken
			a.Credentials[openAIAuthModeCredentialKey] = OpenAIAuthModeAgentIdentity
		}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			account := ticketTestAccount(41)
			account.Extra = map[string]any{OpenAICPSEnabledExtraKey: true, OpenAICPSTicketEnabledExtraKey: true}
			test.edit(account)
			require.Equal(t, test.want, account.IsOpenAICPSModeEnabled())
			require.Equal(t, test.want, account.IsOpenAICPSCodexTicketEnabled())
			if test.want {
				require.NoError(t, ValidateOpenAICPSAccount(account))
			} else {
				require.Error(t, ValidateOpenAICPSAccount(account))
			}
		})
	}
	require.False(t, (*Account)(nil).IsOpenAICPSModeEnabled())
}

func TestOpenAICPSRejectsConflictingRequestModes(t *testing.T) {
	for _, key := range []string{"openai_excel_bps", "openai_prism_browser"} {
		account := ticketTestAccount(41)
		account.Extra = map[string]any{OpenAICPSEnabledExtraKey: true, key: true}
		require.Error(t, ValidateOpenAICPSAccount(account))
		account.Extra[OpenAICPSEnabledExtraKey] = false
		require.NoError(t, ValidateOpenAICPSAccount(account))
	}
}

func TestOpenAICPSAccountSettingsRejectMalformedAndPreserveIndependentKeys(t *testing.T) {
	for _, key := range accountImportCPSKeys {
		for _, value := range []any{nil, "true", 1, []any{true}, map[string]any{"enabled": true}} {
			extra := map[string]any{key: value}
			require.Error(t, NormalizeOpenAICPSExtra(extra))
			input := importOptionsInput()
			_, err := buildAccountForCreate(input, extra)
			require.Error(t, err)
		}
	}
	account := ticketTestAccount(41)
	account.Extra = map[string]any{OpenAICPSEnabledExtraKey: false, OpenAICPSTicketEnabledExtraKey: true}
	require.NoError(t, ValidateOpenAICPSAccount(account))
	require.False(t, account.IsOpenAICPSCodexTicketEnabled())
	require.NoError(t, validateOpenAICPSAccountPatch(account, map[string]any{OpenAICPSEnabledExtraKey: true}, nil))
	require.False(t, account.IsOpenAICPSModeEnabled(), "校验 patch 不能修改原快照")
	account.Extra[OpenAICPSEnabledExtraKey] = true
	require.Error(t, validateOpenAICPSAccountPatch(account, nil, map[string]any{openAIAuthModeCredentialKey: OpenAIAuthModeAgentIdentity}))
}
