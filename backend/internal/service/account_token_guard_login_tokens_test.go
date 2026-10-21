package service

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/stretchr/testify/require"
)

func credentialLoginTestJWT(payload string) string {
	return "header." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".signature"
}

func TestAccountTokenGuardLoginExtractsIdentityAndNormalizesExpiry(t *testing.T) {
	token := credentialLoginTestJWT(`{"email":"USER@example.com","exp":2000000000,"https://api.openai.com/auth":{"chatgpt_account_id":"workspace-a","chatgpt_user_id":"user-a","chatgpt_plan_type":"pro"}}`)
	credentials, err := credentialLoginTokens(map[string]any{"access_token": token,
		"refresh_token": "test-refresh", "id_token": token, "expires_at": float64(2_000_000_000),
		"password": "must-not-store", "mfa_secret": "must-not-store"}, "user@example.com")
	require.NoError(t, err)
	require.Equal(t, "workspace-a", credentials["chatgpt_account_id"])
	require.Equal(t, "user-a", credentials["chatgpt_user_id"])
	require.Equal(t, "pro", credentials["plan_type"])
	require.Equal(t, openai.ClientID, credentials["client_id"])
	require.Equal(t, time.Unix(2_000_000_000, 0).UTC().Format(time.RFC3339), credentials["expires_at"])
	require.NotContains(t, credentials, "password")
	require.NotContains(t, credentials, "mfa_secret")
}

func TestAccountTokenGuardLoginRejectsIdentityMismatchBeforeWrite(t *testing.T) {
	for _, scenario := range []string{"email", "workspace", "client"} {
		t.Run(scenario, func(t *testing.T) {
			account := &Account{Credentials: map[string]any{"chatgpt_account_id": "workspace-a", "client_id": openai.ClientID}}
			input := map[string]any{"access_token": "test-access", "refresh_token": "test-refresh"}
			switch scenario {
			case "email":
				input["id_token"] = credentialLoginTestJWT(`{"email":"other@example.com"}`)
			case "workspace":
				input["chatgpt_account_id"] = "workspace-b"
			case "client":
				input["client_id"] = openai.ExcelClientID
			}
			credential, err := credentialLoginTokens(input, "user@example.com")
			if scenario != "email" {
				err = validateCredentialLoginIdentity(account, credential)
			}
			require.Error(t, err)
		})
	}
}

func TestAccountTokenGuardLoginRejectsNonStringOrBlankTokens(t *testing.T) {
	for _, value := range []any{123, true, nil, "", "   "} {
		for _, key := range []string{"access_token", "refresh_token"} {
			input := map[string]any{"access_token": "test-access", "refresh_token": "test-refresh"}
			input[key] = value
			credential, err := credentialLoginTokens(input, "user@example.com")
			require.Error(t, err)
			require.Nil(t, credential)
		}
	}
}

func TestAccountTokenGuardLoginPreservesLegacyWorkspaceAndJWTIdentity(t *testing.T) {
	for _, credentials := range []map[string]any{
		{"workspace_id": "workspace-a"},
		{"account_id": "workspace-a"},
		{"access_token": credentialLoginTestJWT(`{"https://api.openai.com/auth":{"chatgpt_account_id":"workspace-a"}}`)},
		{"id_token": credentialLoginTestJWT(`{"https://api.openai.com/auth":{"chatgpt_account_id":"workspace-a"}}`)},
	} {
		account := &Account{Credentials: credentials}
		require.NoError(t, validateCredentialLoginIdentity(account, map[string]any{"chatgpt_account_id": "workspace-a"}))
		require.Error(t, validateCredentialLoginIdentity(account, map[string]any{"chatgpt_account_id": "workspace-b"}))
	}
}

func TestAccountTokenGuardLoginNormalizesLegacyReturnedWorkspace(t *testing.T) {
	credentials, err := credentialLoginTokens(map[string]any{"access_token": "test-access",
		"refresh_token": "test-refresh", "account_id": "workspace-a"}, "user@example.com")
	require.NoError(t, err)
	require.Equal(t, "workspace-a", credentials["chatgpt_account_id"])
	account := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Name: "user@example.com",
		Credentials: map[string]any{"email": "different@example.com"}}
	require.False(t, credentialLoginAccountMatches(account, "user@example.com"))
}
