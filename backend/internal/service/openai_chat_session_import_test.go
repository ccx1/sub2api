package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAccountImportChatSessionIDPersistenceAndExplicitFalse(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled = true
	settings.Extra[OpenAIChatSessionIDExtraKey] = true
	svc, repo := accountImportDefaultTestService(t, settings)
	input := accountImportDefaultTestInput()
	input.Type = AccountTypeAPIKey
	input.Credentials = map[string]any{"api_key": "fixture-key"}
	account, err := svc.CreateAccount(context.Background(), input)
	require.NoError(t, err)
	require.Same(t, account, repo.created)
	require.Equal(t, true, account.Extra[OpenAIChatSessionIDExtraKey])
	input.Extra = map[string]any{OpenAIChatSessionIDExtraKey: false}
	account, err = svc.CreateAccount(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, false, account.Extra[OpenAIChatSessionIDExtraKey])
	input.Platform = PlatformGemini
	input.Extra = nil
	prepared, err := svc.applyAccountImportDefaults(context.Background(), input)
	require.NoError(t, err)
	require.NotContains(t, prepared.Extra, OpenAIChatSessionIDExtraKey)
}

func TestAccountChatSessionIDConfigurationEligibility(t *testing.T) {
	for _, value := range []any{nil, 1, "true", []any{true}} {
		require.Error(t, validateAccountGatewayValues(map[string]any{OpenAIChatSessionIDExtraKey: value}, nil))
	}
	for _, enabled := range []bool{false, true} {
		extra := map[string]any{OpenAIChatSessionIDExtraKey: enabled}
		require.NoError(t, validateAccountGatewayPatch(&Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey}, extra, nil))
		require.Error(t, validateAccountGatewayPatch(&Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth}, extra, nil))
		require.Error(t, validateAccountGatewayPatch(&Account{Platform: PlatformGemini, Type: AccountTypeAPIKey}, extra, nil))
	}
}

func TestAccountGatewayUpdateUsesTargetSchedulingIdentity(t *testing.T) {
	oauth := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	key := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	options := map[string]any{OpenAIChatSessionIDExtraKey: true}
	require.NoError(t, validateAccountGatewayUpdate(oauth, &UpdateAccountInput{Type: AccountTypeAPIKey, Extra: options}))
	require.Error(t, validateAccountGatewayUpdate(key, &UpdateAccountInput{Type: AccountTypeOAuth, Extra: options}))
	threshold := map[string]any{accountSchedulingThresholdCredentialKey: 80}
	require.NoError(t, validateAccountGatewayUpdate(&Account{Platform: PlatformGemini}, &UpdateAccountInput{Platform: PlatformOpenAI, Credentials: threshold}))
	require.Error(t, validateAccountGatewayUpdate(key, &UpdateAccountInput{Platform: PlatformGemini, Credentials: threshold}))
	changed := &Account{Platform: PlatformGemini, Type: AccountTypeAPIKey, Extra: options, Credentials: threshold}
	clearInapplicableAccountModelCapabilities(changed)
	require.NotContains(t, changed.Extra, OpenAIChatSessionIDExtraKey)
	require.NotContains(t, changed.Credentials, accountSchedulingThresholdCredentialKey)
}
