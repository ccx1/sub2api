//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type modelCapabilityUpdateRepo struct {
	longContextBillingRepoStub
	writes int
}

func (r *modelCapabilityUpdateRepo) Update(_ context.Context, account *Account) error {
	r.writes++
	r.account = account
	return nil
}

func (r *modelCapabilityUpdateRepo) ListShadowsByParent(context.Context, int64) ([]*Account, error) {
	return nil, nil
}

func (r *modelCapabilityUpdateRepo) BindGroups(context.Context, int64, []int64) error {
	return nil
}

func modelCapabilityUpdateService(platform, kind string, extra map[string]any) (*adminServiceImpl, *modelCapabilityUpdateRepo) {
	repo := &modelCapabilityUpdateRepo{longContextBillingRepoStub: longContextBillingRepoStub{account: &Account{
		ID: 1, Name: "fixture", Platform: platform, Type: kind, Status: StatusActive,
		Credentials: map[string]any{"api_key": "fixture-only"}, Extra: extra,
	}}}
	return &adminServiceImpl{accountRepo: repo}, repo
}

func TestModelCapabilityUpdateAccountPersistsResultingType(t *testing.T) {
	for _, tc := range []struct {
		name, from, to string
		extra          map[string]any
		valid          bool
	}{
		{"oauth_to_key_enables", AccountTypeOAuth, AccountTypeAPIKey, map[string]any{chatReasoningContentExtraKey: true}, true},
		{"key_to_oauth_without_flag", AccountTypeAPIKey, AccountTypeOAuth, nil, true},
		{"key_to_oauth_rejects_flag", AccountTypeAPIKey, AccountTypeOAuth, map[string]any{chatReasoningContentExtraKey: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inherited := map[string]any{}
			if tc.name == "key_to_oauth_without_flag" {
				inherited[chatReasoningContentExtraKey] = true
				inherited[imageInputModelsExtraKey] = []string{"vision-a"}
			}
			svc, repo := modelCapabilityUpdateService(PlatformOpenAI, tc.from, inherited)
			updated, err := svc.UpdateAccount(t.Context(), 1, &UpdateAccountInput{Type: tc.to, Extra: tc.extra})
			if !tc.valid {
				require.Error(t, err)
				require.Zero(t, repo.writes)
				return
			}
			require.NoError(t, err)
			require.Equal(t, 1, repo.writes)
			require.Equal(t, tc.to, repo.account.Type)
			require.Equal(t, tc.to == AccountTypeAPIKey, rawChatCompletionsReasoningCompatEnabled(updated))
			if tc.to == AccountTypeOAuth {
				require.NotContains(t, repo.account.Extra, chatReasoningContentExtraKey)
				require.True(t, accountDeclaresImageInputModel(updated, "vision-a"), "image declaration remains applicable to OpenAI OAuth")
			}
		})
	}
}

func TestModelCapabilityUpdateAccountPreservesExplicitPlatformPatch(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		svc, repo := modelCapabilityUpdateService(PlatformAnthropic, AccountTypeAPIKey, map[string]any{"tls_fingerprint_enabled": true})
		updated, err := svc.UpdateAccount(t.Context(), 1, &UpdateAccountInput{
			Platform: PlatformOpenAI, Extra: map[string]any{
				chatReasoningContentExtraKey: enabled, imageInputModelsExtraKey: []any{" vision-a ", "VISION-A"},
				"tls_fingerprint_enabled": true,
			},
		})
		require.NoError(t, err)
		require.Equal(t, 1, repo.writes)
		require.Equal(t, PlatformOpenAI, repo.account.Platform)
		require.Equal(t, enabled, repo.account.Extra[chatReasoningContentExtraKey])
		require.Equal(t, []string{"vision-a"}, AccountDeclaredImageInputModels(repo.account))
		require.Equal(t, enabled, rawChatCompletionsReasoningCompatEnabled(updated))
		require.True(t, accountDeclaresImageInputModel(updated, "vision-a"))
		require.Equal(t, true, repo.account.Extra["tls_fingerprint_enabled"])
	}
}

func TestModelCapabilityUpdateAccountClearsInapplicableInheritedPlatformFields(t *testing.T) {
	for _, patch := range []map[string]any{nil, {"tls_fingerprint_enabled": true}} {
		svc, repo := modelCapabilityUpdateService(PlatformOpenAI, AccountTypeAPIKey, map[string]any{
			imageInputModelsExtraKey: []string{"vision-a"}, chatReasoningContentExtraKey: true, "tls_fingerprint_enabled": true,
		})
		updated, err := svc.UpdateAccount(t.Context(), 1, &UpdateAccountInput{Platform: PlatformAnthropic, Extra: patch})
		require.NoError(t, err)
		require.Equal(t, 1, repo.writes)
		require.NotContains(t, repo.account.Extra, imageInputModelsExtraKey)
		require.NotContains(t, repo.account.Extra, chatReasoningContentExtraKey)
		require.False(t, rawChatCompletionsReasoningCompatEnabled(updated))
		require.False(t, accountDeclaresImageInputModel(updated, "vision-a"))
		require.Equal(t, true, repo.account.Extra["tls_fingerprint_enabled"])
	}
}

func TestModelCapabilityUpdateAccountRejectsIneligiblePlatformPatchBeforeSave(t *testing.T) {
	svc, repo := modelCapabilityUpdateService(PlatformOpenAI, AccountTypeAPIKey, map[string]any{})
	_, err := svc.UpdateAccount(t.Context(), 1, &UpdateAccountInput{Platform: PlatformAnthropic,
		Extra: map[string]any{imageInputModelsExtraKey: []string{}},
	})
	require.Error(t, err)
	require.Zero(t, repo.writes)
}
