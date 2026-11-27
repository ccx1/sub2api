//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPassthroughImportSettingsRoundTrip(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Extra = map[string]any{"openai_passthrough_model_filter": true}
	svc, repo := accountImportSettingsService(t, settings)
	saved, err := svc.UpdateAccountImportSettings(context.Background(), settings)
	require.NoError(t, err)
	loaded, err := svc.GetAccountImportSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, saved, loaded)
	require.Equal(t, true, loaded.Extra["openai_passthrough_model_filter"])
	require.NotContains(t, loaded.Extra, "openai_passthrough")
	settings.Extra["openai_passthrough"] = false
	saved, err = svc.UpdateAccountImportSettings(context.Background(), settings)
	require.NoError(t, err)
	require.Equal(t, false, saved.Extra["openai_passthrough_model_filter"])
	require.Equal(t, true, settings.Extra["openai_passthrough_model_filter"], "不能修改调用方的默认值")
	writes := repo.writes
	for _, value := range []any{"true", nil, 1} {
		settings.Extra["openai_passthrough_model_filter"] = value
		_, err = svc.UpdateAccountImportSettings(context.Background(), settings)
		require.Error(t, err)
	}
	require.Equal(t, writes, repo.writes)
	settings.Extra = map[string]any{}
	settings.Credentials = map[string]any{"model_mapping": map[string]string{"source": "target"}}
	_, err = svc.UpdateAccountImportSettings(context.Background(), settings)
	require.Error(t, err, "全局默认不能扩大凭据权限")
	old, _ := accountImportSettingsService(t, DefaultAccountImportSettings())
	loaded, err = old.GetAccountImportSettings(context.Background())
	require.NoError(t, err)
	require.NotContains(t, loaded.Extra, "openai_passthrough_model_filter")
}

func TestPassthroughImportCreatesPersistedSourceWhitelist(t *testing.T) {
	for _, kind := range []string{AccountTypeAPIKey, AccountTypeOAuth, AccountTypeSetupToken} {
		for _, explicit := range []string{"inherit", "filter off", "passthrough off", "legacy passthrough", "no defaults"} {
			t.Run(kind+"/"+explicit, func(t *testing.T) {
				settings := DefaultAccountImportSettings()
				settings.Enabled, settings.ProtectionEnabled, settings.CodexTicketEnabled = explicit != "no defaults", false, false
				settings.Extra = map[string]any{"openai_passthrough": true, "openai_passthrough_model_filter": true}
				svc, repo := accountImportDefaultTestService(t, settings)
				input := accountImportDefaultTestInput()
				input.Type = kind
				input.Credentials = map[string]any{"access_token": "synthetic-token", "api_key": "synthetic-key", "model_mapping": map[string]any{"source-model": "target-model"}}
				input.Extra = map[string]any{"unrelated": "keep"}
				if explicit == "filter off" {
					input.Extra["openai_passthrough_model_filter"] = false
				}
				if explicit == "passthrough off" {
					input.Extra["openai_passthrough"] = false
				}
				if explicit == "legacy passthrough" {
					input.Extra["openai_oauth_passthrough"] = true
				}
				created, err := svc.CreateAccount(context.Background(), input)
				require.NoError(t, err)
				require.Same(t, created, repo.created)
				require.Equal(t, "keep", created.Extra["unrelated"])
				require.Equal(t, "target-model", created.GetModelMapping()["source-model"])
				if explicit == "inherit" || explicit == "legacy passthrough" {
					require.True(t, created.IsOpenAIPassthroughModelFilterEnabled())
					require.True(t, created.IsModelSupported("source-model"))
					require.False(t, created.IsModelSupported("target-model"), "映射目标不作为透传来源白名单")
				} else {
					require.False(t, created.IsOpenAIPassthroughModelFilterEnabled())
				}
				if explicit == "passthrough off" {
					require.Equal(t, false, created.Extra["openai_passthrough_model_filter"])
				}
				if explicit == "filter off" {
					require.True(t, created.IsModelSupported("any-model"))
				}
			})
		}
	}
}

func TestPassthroughImportDoesNotApplyToOtherPlatforms(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled, settings.ProtectionEnabled, settings.CodexTicketEnabled = true, false, false
	settings.Extra = map[string]any{"openai_passthrough": true, "openai_passthrough_model_filter": true}
	svc, repo := accountImportDefaultTestService(t, settings)
	input := accountImportDefaultTestInput()
	input.Platform, input.Type = PlatformAnthropic, AccountTypeAPIKey
	input.Credentials = map[string]any{"api_key": "synthetic-key"}
	created, err := svc.CreateAccount(context.Background(), input)
	require.NoError(t, err)
	require.Same(t, created, repo.created)
	require.NotContains(t, created.Extra, "openai_passthrough")
	require.NotContains(t, created.Extra, "openai_passthrough_model_filter")
}

func TestPassthroughImportDoesNotChangeCopilotModelSemantics(t *testing.T) {
	input := &CreateAccountInput{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Extra: map[string]any{"openai_copilot_sdk": true}}
	settings := DefaultAccountImportSettings()
	settings.Extra["openai_passthrough_model_filter"] = true
	applyAccountImportGatewayDefaults(input, &settings)
	require.NotContains(t, input.Extra, "openai_passthrough_model_filter")
}

func TestPassthroughBulkFilterChecksAllTargetsAndKeepsPartialPatch(t *testing.T) {
	for _, compatible := range []bool{true, false} {
		repo := &accountRepoStubForBulkUpdate{getByIDAccounts: map[int64]*Account{}}
		ids := make([]int64, 101)
		for i := range ids {
			ids[i] = int64(i + 1)
			repo.getByIDAccounts[ids[i]] = &Account{ID: ids[i], Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
		}
		if !compatible {
			repo.getByIDAccounts[101].Platform = PlatformGemini
		}
		svc := &adminServiceImpl{accountRepo: repo}
		result, err := svc.BulkUpdateAccounts(context.Background(), &BulkUpdateAccountsInput{AccountIDs: ids, Extra: map[string]any{"openai_passthrough_model_filter": false}})
		if compatible {
			require.NoError(t, err)
			require.Equal(t, 101, result.Success)
			require.Equal(t, map[string]any{"openai_passthrough_model_filter": false}, repo.lastBulkUpdate.Extra)
			require.Empty(t, repo.lastBulkUpdate.Credentials)
		} else {
			require.Error(t, err)
			require.Zero(t, repo.bulkUpdateCalls)
		}
	}
}
