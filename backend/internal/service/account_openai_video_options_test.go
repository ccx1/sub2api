//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAIVideoCreatePathDefaultsPersistAndApply(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled, settings.ProtectionEnabled, settings.CodexTicketEnabled = true, false, false
	settings.Credentials = map[string]any{openAIVideoCreatePathCredential: "/v1/videos/generations"}
	stored, _ := accountImportSettingsService(t, settings)
	_, err := stored.UpdateAccountImportSettings(context.Background(), settings)
	require.NoError(t, err)
	loaded, err := stored.GetAccountImportSettings(context.Background())
	require.NoError(t, err)
	for _, explicit := range []any{nil, "", "/v1/videos"} {
		svc, repo := accountImportDefaultTestService(t, *loaded)
		input := accountImportDefaultTestInput()
		input.Platform, input.Type = PlatformOpenAI, AccountTypeAPIKey
		input.Credentials = map[string]any{"api_key": "fixture-key", "openai_capabilities": []string{"videos"}}
		if explicit != nil {
			input.Credentials[openAIVideoCreatePathCredential] = explicit
		}
		created, err := svc.CreateAccount(context.Background(), input)
		require.NoError(t, err)
		require.Same(t, created, repo.created)
		want := "/v1/videos/generations"
		if explicit != nil {
			want = "/v1/videos"
		}
		path, err := openAIVideoCreatePath(created)
		require.NoError(t, err)
		require.Equal(t, want, path)
	}
}

func TestOpenAIVideoCreatePathValidationAndNonApplicableDefaults(t *testing.T) {
	for _, platform := range []string{PlatformAnthropic, PlatformQwen, PlatformOpenAI} {
		kind := AccountTypeAPIKey
		if platform == PlatformOpenAI {
			kind = AccountTypeOAuth
		}
		account := &Account{Platform: platform, Type: kind}
		require.Error(t, validateOpenAIVideoCreatePath(account, map[string]any{openAIVideoCreatePathCredential: "/v1/videos/generations"}))
		settings := DefaultAccountImportSettings()
		settings.Credentials = map[string]any{openAIVideoCreatePathCredential: "/v1/videos/generations"}
		input := &CreateAccountInput{Platform: platform, Type: kind}
		applyOpenAIVideoImportDefault(input, &settings)
		require.NotContains(t, input.Credentials, openAIVideoCreatePathCredential)
	}
	settings := DefaultAccountImportSettings()
	settings.Credentials = map[string]any{openAIVideoCreatePathCredential: "/v1/videos?next=elsewhere"}
	require.Error(t, normalizeAccountImportSettings(&settings))
}

func TestOpenAIVideoCreatePathBulkChecksEveryTarget(t *testing.T) {
	for _, compatible := range []bool{false, true} {
		platform := PlatformQwen
		if compatible {
			platform = PlatformOpenAI
		}
		repo := &accountRepoStubForBulkUpdate{getByIDAccounts: map[int64]*Account{
			1: {ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
			2: {ID: 2, Platform: platform, Type: AccountTypeAPIKey},
		}}
		svc := &adminServiceImpl{accountRepo: repo}
		patch := map[string]any{openAIVideoCreatePathCredential: "/v1/videos/generations"}
		result, err := svc.BulkUpdateAccounts(context.Background(), &BulkUpdateAccountsInput{AccountIDs: []int64{1, 2}, Credentials: patch})
		if compatible {
			require.NoError(t, err)
			require.Equal(t, 2, result.Success)
			require.Equal(t, patch, repo.lastBulkUpdate.Credentials)
		} else {
			require.Error(t, err)
			require.Zero(t, repo.bulkUpdateCalls)
		}
	}
}
