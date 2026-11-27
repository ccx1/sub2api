//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAIRPMImportDefaultsRoundTripAndExplicitZero(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled, settings.ProtectionEnabled, settings.CodexTicketEnabled = true, false, false
	settings.OpenAIRPMLimit = new(12)
	store, _ := accountImportSettingsService(t, settings)
	_, err := store.UpdateAccountImportSettings(t.Context(), settings)
	require.NoError(t, err)
	loaded, err := store.GetAccountImportSettings(t.Context())
	require.NoError(t, err)
	require.Equal(t, 12, *loaded.OpenAIRPMLimit)
	for _, explicit := range []bool{false, true} {
		svc, repo := accountImportDefaultTestService(t, *loaded)
		input := accountImportDefaultTestInput()
		input.Type = AccountTypeOAuth
		if explicit {
			input.Extra = map[string]any{"base_rpm": 0}
		}
		created, err := svc.CreateAccount(t.Context(), input)
		require.NoError(t, err)
		require.Same(t, created, repo.created)
		if explicit {
			require.Zero(t, created.GetBaseRPM())
		} else {
			require.Equal(t, 12, created.GetBaseRPM())
		}
	}
}

func TestOpenAIRPMSettingsRejectSpecialRoutesUntilCleared(t *testing.T) {
	for _, key := range []string{AccountExecutionModeExtraKey, OpenAICPSEnabledExtraKey, "openai_siwc", excelBPSExtraKey, "openai_prism_browser"} {
		account := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"access_token": "fixture"}, Extra: map[string]any{"base_rpm": 12}}
		value := any(true)
		if key == AccountExecutionModeExtraKey {
			value = AccountExecutionModeVM2API
		}
		require.Error(t, validateOpenAIRPMExtra(account, map[string]any{key: value}), key)
		require.NoError(t, validateOpenAIRPMExtra(account, map[string]any{key: value, "base_rpm": 0}), key)
	}
	account := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	for _, raw := range []any{-1, 1.5, true, 1_000_001} {
		require.Error(t, validateOpenAIRPMExtra(account, map[string]any{"base_rpm": raw}))
	}
}

func TestSharedOpenAIRPMCreateAndOwnerScopedUpdate(t *testing.T) {
	svc, repo, input := sharedDailyCooldownFixture()
	input.Platform, input.Type = PlatformOpenAI, AccountTypeOAuth
	input.Credentials = map[string]any{"access_token": "fixture-only"}
	input.OpenAIRPMLimit = new(25)
	view, err := svc.Create(t.Context(), 7, input)
	require.NoError(t, err)
	require.NotNil(t, view.OpenAIRPMLimit)
	require.Equal(t, 25, *view.OpenAIRPMLimit)
	require.Equal(t, 25, repo.accounts.account.GetBaseRPM())
	input.Credentials = nil
	input.OpenAIRPMLimit = new(0)
	_, err = svc.Update(t.Context(), 8, 1, input)
	require.ErrorIs(t, err, ErrSharedPoolAccountNotFound)
	require.Zero(t, repo.updateCalls)
	_, err = svc.Update(t.Context(), 7, 1, input)
	require.NoError(t, err)
	require.NotNil(t, repo.last.OpenAIRPMLimit)
	require.Zero(t, *repo.last.OpenAIRPMLimit)
}
