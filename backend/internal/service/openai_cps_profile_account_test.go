//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAICPSProfileDefaultsExplicitPerKeyPrecedence(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled = true
	defaultProfile := map[string]any{"client": "desktop", "platform": "macos", "versionMode": "latest"}
	settings.Extra = map[string]any{OpenAICPSEnabledExtraKey: true, OpenAICPSProfileExtraKey: defaultProfile, OpenAICPSTLSStrategyExtraKey: "compat"}
	svc, _ := accountImportDefaultTestService(t, settings)
	input := accountImportDefaultTestInput()
	custom := map[string]any{"mode": "custom", "userAgent": "codex_exec/0.155.0"}
	input.Extra = map[string]any{OpenAICPSProfileExtraKey: custom, OpenAICPSTLSStrategyExtraKey: "inherit"}
	prepared, err := svc.applyAccountImportDefaults(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, custom, prepared.Extra[OpenAICPSProfileExtraKey])
	require.Equal(t, "inherit", prepared.Extra[OpenAICPSTLSStrategyExtraKey])
	require.Equal(t, true, prepared.Extra[OpenAICPSEnabledExtraKey])
	require.Len(t, input.Extra, 2)
	input.Extra = nil
	prepared, err = svc.applyAccountImportDefaults(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, defaultProfile, prepared.Extra[OpenAICPSProfileExtraKey])
	require.Equal(t, "compat", prepared.Extra[OpenAICPSTLSStrategyExtraKey])
}

func TestOpenAICPSProfileValidationBeforeBulkAndExtraWrite(t *testing.T) {
	account := ticketTestAccount(41)
	for _, extra := range []map[string]any{{OpenAICPSProfileExtraKey: map[string]any{"mode": "custom", "userAgent": "bad\r\nvalue"}}, {OpenAICPSTLSStrategyExtraKey: "bad"}} {
		repo := &accountRepoStubForBulkUpdate{getByIDsAccounts: []*Account{account}}
		svc := &adminServiceImpl{accountRepo: repo}
		_, err := svc.BulkUpdateAccounts(t.Context(), &BulkUpdateAccountsInput{AccountIDs: []int64{41}, Extra: extra})
		require.Error(t, err)
		require.Zero(t, repo.bulkUpdateCalls)
		extraRepo := &prismExtraRepo{account: account}
		svc = &adminServiceImpl{accountRepo: extraRepo}
		require.Error(t, svc.UpdateAccountExtra(t.Context(), account.ID, extra))
		require.Nil(t, extraRepo.updates)
	}
}

func TestOpenAICPSProfileImportSettingsRejectsInvalidBeforePersist(t *testing.T) {
	for _, extra := range []map[string]any{{OpenAICPSProfileExtraKey: map[string]any{"client": "desktop", "platform": "macos", "versionMode": "fixed", "codexVersion": "0.153.4"}}, {OpenAICPSTLSStrategyExtraKey: "bad"}} {
		settings := DefaultAccountImportSettings()
		settings.Extra = extra
		svc, repo := accountImportSettingsService(t, DefaultAccountImportSettings())
		_, err := svc.UpdateAccountImportSettings(context.Background(), settings)
		require.Error(t, err)
		require.Zero(t, repo.writes)
	}
}
