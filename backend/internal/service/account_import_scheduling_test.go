package service

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOAuthImportSchedulingPersistsThroughRealCreate(t *testing.T) {
	for _, source := range []string{AccountImportSourceJSON, AccountImportSourceTwoFA} {
		for _, enabled := range []bool{false, true} {
			settings := DefaultAccountImportSettings()
			settings.JSONImportAutoSchedule = map[string]bool{PlatformOpenAI: source != AccountImportSourceJSON || enabled}
			settings.TwoFALoginAutoSchedule = map[string]bool{PlatformOpenAI: source != AccountImportSourceTwoFA || enabled}
			svc, repo := accountImportDefaultTestService(t, settings)
			input := accountImportDefaultTestInput()
			input.Type, input.ImportSource = AccountTypeOAuth, source
			account, err := svc.CreateAccount(context.Background(), input)
			require.NoError(t, err)
			require.Same(t, account, repo.created)
			require.Equal(t, enabled, repo.created.Schedulable)
			if !enabled {
				require.Equal(t, true, repo.created.Extra[OAuthImportSchedulingPausedKey])
			}
		}
	}
}

func TestOAuthImportSchedulingOldDefaultAndIncompleteCredentials(t *testing.T) {
	for _, complete := range []bool{false, true} {
		svc, repo := accountImportDefaultTestService(t, DefaultAccountImportSettings())
		input := accountImportDefaultTestInput()
		input.Type, input.ImportSource = AccountTypeOAuth, AccountImportSourceJSON
		if !complete {
			input.Credentials = map[string]any{"email": "synthetic@example.test"}
		}
		_, err := svc.CreateAccount(context.Background(), input)
		require.NoError(t, err)
		require.Equal(t, complete, repo.created.Schedulable)
	}
}

func TestVertexPartialCredentialEditRetainsAuthMode(t *testing.T) {
	repo := &updateAccountCredsRepoStub{account: &Account{ID: 902, Platform: PlatformGemini, Type: AccountTypeServiceAccount,
		Status: StatusActive, Credentials: map[string]any{"auth_mode": vertexAuthModeAPIKey, "api_key": "synthetic-key", "location": "global"}}}
	svc := &adminServiceImpl{accountRepo: repo}
	updated, err := svc.UpdateAccount(context.Background(), 902, &UpdateAccountInput{Credentials: map[string]any{"location": "us"}})
	require.NoError(t, err)
	require.Equal(t, vertexAuthModeAPIKey, updated.GetCredential("auth_mode"))
	require.True(t, updated.IsVertexAPIKey(), "actual Vertex request builder must retain API key authentication")
	req, err := http.NewRequest(http.MethodPost, "https://aiplatform.googleapis.com/v1/publishers/google/models/test:generateContent", nil)
	require.NoError(t, err)
	require.NoError(t, setVertexGeminiAuth(context.Background(), req, updated, nil))
	require.Equal(t, "synthetic-key", req.Header.Get("x-goog-api-key"))
	require.Equal(t, "synthetic-key", updated.GetCredential("api_key"))
	_, err = svc.UpdateAccount(context.Background(), 902, &UpdateAccountInput{Credentials: map[string]any{"auth_mode": "broken"}})
	require.ErrorContains(t, err, "authentication mode")
	require.Equal(t, 1, repo.updateCalls)
}

func TestQwenCapabilityContainersSurviveOrdinaryAccountEdit(t *testing.T) {
	for _, capabilities := range []any{map[string]any{}, []any{}, map[string]any{"chat_completions": false, "embeddings": false}} {
		repo := &updateAccountCredsRepoStub{account: &Account{ID: 903, Platform: PlatformQwen, Type: AccountTypeAPIKey, Status: StatusActive,
			Credentials: map[string]any{"api_key": "synthetic", "base_url": "https://example.test/v1", "openai_capabilities": capabilities}}}
		svc := &adminServiceImpl{accountRepo: repo}
		beforeText := repo.account.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityChatCompletions)
		beforeEmbeddings := repo.account.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityEmbeddings)
		updated, err := svc.UpdateAccount(context.Background(), 903, &UpdateAccountInput{Credentials: map[string]any{"base_url": "https://example.test/v1", "openai_capabilities": capabilities}})
		require.NoError(t, err)
		require.Equal(t, capabilities, updated.Credentials["openai_capabilities"])
		require.Equal(t, beforeText, updated.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityChatCompletions))
		require.Equal(t, beforeEmbeddings, updated.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityEmbeddings))
		require.False(t, updated.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityVideos))
	}
}
