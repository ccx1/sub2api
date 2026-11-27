package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/stretchr/testify/require"
)

func TestSIWCActivationRequiresMatchingIndependentGrant(t *testing.T) {
	reauth, reader, repo, _, _, _ := newReauthTestService("acct-1")
	defer reauth.oauth.Stop()
	store := &siwcTestRepo{reauthTestRepo: repo}
	reauth.repo = store
	admin := &adminServiceImpl{openaiOAuthReauth: reauth}
	account := reader.account
	account.Extra = map[string]any{OpenAISIWCEnabledKey: true}
	require.Error(t, admin.validateSIWCAccount(t.Context(), account))
	grant := siwcGrant{AccessToken: "siwc", RefreshToken: "refresh", ClientID: "client", Subject: "subject", Email: account.GetCredential("email"), Workspace: account.GetCredential("chatgpt_account_id"), Scope: openai.SIWCDirectScope}
	raw, err := json.Marshal(grant)
	require.NoError(t, err)
	store.ciphertext, err = reauth.encryptor.Encrypt(string(raw))
	require.NoError(t, err)
	require.NoError(t, admin.validateSIWCAccount(t.Context(), account))
	require.Error(t, admin.validateSIWCAccountPatch(t.Context(), account, nil, map[string]any{"email": "other@example.com"}))
	require.Equal(t, grant.Email, account.GetCredential("email"), "校验不能修改真实账号")
	account.Extra[AccountExecutionModeExtraKey] = AccountExecutionModeVM2API
	require.Error(t, admin.validateSIWCAccount(t.Context(), account))
	delete(account.Extra, AccountExecutionModeExtraKey)
	account.Extra[OpenAISIWCEnabledKey] = false
	require.NoError(t, (&adminServiceImpl{}).validateSIWCAccount(t.Context(), account))
	account.Extra[OpenAISIWCEnabledKey] = "true"
	require.Error(t, admin.validateSIWCAccount(context.Background(), account))
}
