//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAccountGatewayDefaultsCreateAndExplicitOverrides(t *testing.T) {
	for _, tc := range []struct {
		name, platform, kind string
		credentials          map[string]any
		extra                map[string]any
		cache                bool
		mode                 string
	}{
		{"relay inherits", PlatformGemini, AccountTypeAPIKey, map[string]any{"base_url": "https://relay.example.invalid", "api_key": "fixture-key"}, nil, true, WebSearchModeDefault},
		{"explicit false wins", PlatformGemini, AccountTypeAPIKey, map[string]any{"base_url": "https://relay.example.invalid", "api_key": "fixture-key", GeminiExplicitCacheUpstreamCredentialKey: false}, nil, false, WebSearchModeDefault},
		{"official excluded", PlatformGemini, AccountTypeAPIKey, map[string]any{"api_key": "fixture-key"}, nil, false, WebSearchModeDefault},
		{"OpenAI key inherits", PlatformOpenAI, AccountTypeAPIKey, map[string]any{"api_key": "fixture-key"}, nil, false, WebSearchModeEnabled},
		{"explicit search off", PlatformOpenAI, AccountTypeAPIKey, map[string]any{"api_key": "fixture-key"}, map[string]any{featureKeyWebSearchEmulation: WebSearchModeDisabled}, false, WebSearchModeDisabled},
		{"OAuth excluded", PlatformOpenAI, AccountTypeOAuth, map[string]any{"access_token": "fixture-token"}, nil, false, WebSearchModeDefault},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := DefaultAccountImportSettings()
			settings.Enabled, settings.ProtectionEnabled, settings.CodexTicketEnabled = true, false, false
			settings.Credentials = map[string]any{GeminiExplicitCacheUpstreamCredentialKey: true, GeminiExplicitCacheUpstreamMaxTTLCredentialKey: 3600}
			settings.Extra[featureKeyWebSearchEmulation] = WebSearchModeEnabled
			svc, repo := accountImportDefaultTestService(t, settings)
			input := accountImportDefaultTestInput()
			input.Platform, input.Type, input.Credentials, input.Extra = tc.platform, tc.kind, tc.credentials, tc.extra
			created, err := svc.CreateAccount(context.Background(), input)
			require.NoError(t, err)
			require.Same(t, created, repo.created)
			require.Equal(t, tc.cache, created.GeminiExplicitCacheUpstreamEnabled())
			require.Equal(t, tc.mode, created.GetWebSearchEmulationMode())
			if tc.cache {
				require.Equal(t, time.Hour, created.GeminiExplicitCacheUpstreamMaxTTL())
			}
		})
	}
}

func TestAccountGatewayImportSettingsRoundTripAndRejectSecrets(t *testing.T) {
	settings := DefaultAccountImportSettings()
	svc, repo := accountImportSettingsService(t, settings)
	settings.Credentials = map[string]any{GeminiExplicitCacheUpstreamCredentialKey: false, GeminiExplicitCacheUpstreamMaxTTLCredentialKey: nil}
	settings.Extra[featureKeyWebSearchEmulation] = WebSearchModeDisabled
	_, err := svc.UpdateAccountImportSettings(context.Background(), settings)
	require.NoError(t, err)
	loaded, err := svc.GetAccountImportSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, false, loaded.Credentials[GeminiExplicitCacheUpstreamCredentialKey])
	require.Equal(t, WebSearchModeDisabled, loaded.Extra[featureKeyWebSearchEmulation])
	writes := repo.writes
	settings.Credentials["api_key"] = "never-store-a-global-key"
	_, err = svc.UpdateAccountImportSettings(context.Background(), settings)
	require.Error(t, err)
	require.Equal(t, writes, repo.writes)
}

func TestQwenGatewayDefaultsPersistCreateAndOverride(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled, settings.ProtectionEnabled, settings.CodexTicketEnabled = true, false, false
	settings.Credentials = map[string]any{qwenSessionCacheCredential: true, qwenStrictSessionCredential: true}
	stored, _ := accountImportSettingsService(t, settings)
	_, err := stored.UpdateAccountImportSettings(context.Background(), settings)
	require.NoError(t, err)
	loaded, err := stored.GetAccountImportSettings(context.Background())
	require.NoError(t, err)
	for _, explicit := range []bool{false, true} {
		svc, repo := accountImportDefaultTestService(t, *loaded)
		input := accountImportDefaultTestInput()
		input.Platform, input.Type = PlatformQwen, AccountTypeAPIKey
		input.Credentials = map[string]any{"api_key": "fixture-key"}
		if explicit {
			input.Credentials[qwenSessionCacheCredential] = false
		}
		created, err := svc.CreateAccount(context.Background(), input)
		require.NoError(t, err)
		require.Same(t, created, repo.created)
		require.Equal(t, !explicit, created.QwenSessionCacheEnabled())
		require.True(t, created.QwenStrictSessionAffinity())
	}
	settings.Credentials[qwenSessionCacheCredential] = "true"
	require.Error(t, normalizeAccountImportSettings(&settings))
}

func TestQwenBulkPatchKeepsUnselectedFieldsAndRejectsIneligibleTargets(t *testing.T) {
	for _, compatible := range []bool{false, true} {
		platform := PlatformOpenAI
		if compatible {
			platform = PlatformQwen
		}
		repo := &accountRepoStubForBulkUpdate{getByIDAccounts: map[int64]*Account{
			1: {ID: 1, Platform: PlatformQwen, Type: AccountTypeAPIKey},
			2: {ID: 2, Platform: platform, Type: AccountTypeAPIKey},
		}}
		svc := &adminServiceImpl{accountRepo: repo}
		result, err := svc.BulkUpdateAccounts(context.Background(), &BulkUpdateAccountsInput{AccountIDs: []int64{1, 2}, Credentials: map[string]any{qwenSessionCacheCredential: false}})
		if compatible {
			require.NoError(t, err)
			require.Equal(t, 2, result.Success)
			require.Equal(t, map[string]any{qwenSessionCacheCredential: false}, repo.lastBulkUpdate.Credentials)
		} else {
			require.Error(t, err)
			require.Zero(t, repo.bulkUpdateCalls)
		}
	}
}

func TestAccountGatewayBulkRejectsWholeTargetBeforeWriting(t *testing.T) {
	for _, missing := range []bool{false, true} {
		repo := &accountRepoStubForBulkUpdate{getByIDAccounts: map[int64]*Account{
			1: {ID: 1, Platform: PlatformGemini, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": "https://relay.example.invalid"}},
			2: {ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth},
		}}
		if missing {
			repo.getByIDErrByID = map[int64]error{2: errors.New("target metadata unavailable")}
		}
		svc := &adminServiceImpl{accountRepo: repo}
		_, err := svc.BulkUpdateAccounts(context.Background(), &BulkUpdateAccountsInput{AccountIDs: []int64{1, 2}, Credentials: map[string]any{GeminiExplicitCacheUpstreamCredentialKey: true}})
		require.Error(t, err)
		require.Zero(t, repo.bulkUpdateCalls)
	}
}

func TestAccountGatewayBulkClearsCacheAndPreservesUnrelatedConfiguration(t *testing.T) {
	repo := &accountRepoStubForBulkUpdate{getByIDAccounts: map[int64]*Account{
		1: {ID: 1, Platform: PlatformGemini, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": "https://relay.example.invalid", "api_key": "fixture-key"}},
	}}
	svc := &adminServiceImpl{accountRepo: repo}
	result, err := svc.BulkUpdateAccounts(context.Background(), &BulkUpdateAccountsInput{AccountIDs: []int64{1}, Credentials: map[string]any{GeminiExplicitCacheUpstreamCredentialKey: false, GeminiExplicitCacheUpstreamMaxTTLCredentialKey: nil}})
	require.NoError(t, err)
	require.Equal(t, 1, result.Success)
	require.Equal(t, map[string]any{GeminiExplicitCacheUpstreamCredentialKey: false, GeminiExplicitCacheUpstreamMaxTTLCredentialKey: nil}, repo.lastBulkUpdate.Credentials)
}
