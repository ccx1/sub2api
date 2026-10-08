//go:build unit

package service

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestExclusiveStableIdentityAndSnapshot(t *testing.T) {
	credentials := map[string]any{"chatgpt_account_id": "fixture-account", "chatgpt_user_id": "fixture-user", "access_token": "old"}
	identity := ExclusiveUpstreamIdentity(PlatformOpenAI, credentials)
	require.NotEmpty(t, identity)
	credentials["access_token"] = "rotated"
	require.Equal(t, identity, ExclusiveUpstreamIdentity(PlatformOpenAI, credentials))
	delete(credentials, "chatgpt_account_id")
	require.Empty(t, ExclusiveUpstreamIdentity(PlatformOpenAI, credentials))
	a := &Account{Extra: map[string]any{ExclusiveModeKey: true, ExclusiveActiveKey: true, ExclusiveExpiresAtKey: time.Now().Add(time.Hour).Format(time.RFC3339Nano)}}
	require.True(t, ExclusiveAccountActive(a))
	a.Extra[ExclusiveExpiresAtKey] = time.Now().Add(-time.Second).Format(time.RFC3339Nano)
	require.False(t, ExclusiveAccountActive(a))
	owner := int64(7)
	require.True(t, ExclusiveOwnerGroupAllowed(&Group{}, 0))
	require.False(t, ExclusiveOwnerGroupAllowed(&Group{ExclusiveOwnerUserID: &owner}, 8))
	require.True(t, ExclusiveOwnerGroupAllowed(&Group{ExclusiveOwnerUserID: &owner}, 7))
}

func TestExclusiveIdentityCanonicalSources(t *testing.T) {
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"https://api.openai.com/auth":{"chatgpt_account_id":"account","chatgpt_user_id":"user"}}`))
	fromJWT := ExclusiveUpstreamIdentity(PlatformOpenAI, map[string]any{"access_token": "header." + payload + ".signature"})
	manual := ExclusiveUpstreamIdentity(PlatformOpenAI, map[string]any{"chatgpt_account_id": "account", "chatgpt_user_id": "user"})
	require.Equal(t, manual, ExclusiveUpstreamIdentity(PlatformOpenAI, map[string]any{"chatgpt_account_id": "account", "chatgpt_user_id": "user", "api_key": "untrusted-extra"}, AccountTypeOAuth))
	require.NotEmpty(t, fromJWT)
	require.Equal(t, manual, fromJWT)
	require.Empty(t, ExclusiveUpstreamIdentity(PlatformOpenAI, map[string]any{"chatgpt_account_id": "other", "access_token": "header." + payload + ".signature"}))
	gemini := ExclusiveUpstreamIdentity(PlatformGemini, map[string]any{"email": "Example@Domain.invalid", "project_id": "project"})
	require.Equal(t, gemini, ExclusiveUpstreamIdentity(PlatformGemini, map[string]any{"email": "example@domain.invalid", "project_id": "project"}))
	require.Empty(t, ExclusiveUpstreamIdentity(PlatformGemini, map[string]any{"project_id": "project"}))
	key := ExclusiveUpstreamIdentity(PlatformAnthropic, map[string]any{"api_key": "fixture-key"})
	require.NotEmpty(t, key)
	require.NotContains(t, key, "fixture-key")
	require.Equal(t, key, ExclusiveUpstreamIdentity(PlatformAnthropic, map[string]any{"api_key": "fixture-key", "org_uuid": "untrusted", "account_uuid": "untrusted"}, AccountTypeAPIKey))
}
