package service

import (
	"encoding/base64"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestVM2APIIdentitySurvivesTokenHandoffAndKeyRotation(t *testing.T) {
	token := "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"https://api.openai.com/auth":{"chatgpt_account_id":"account","chatgpt_user_id":"user","chatgpt_plan_type":"plus"}}`)) + ".signature"
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"id_token": token, "refresh_token": "fixture-refresh"}}
	identity := ExclusiveUpstreamIdentity(a.Platform, a.Credentials, a.Type)
	require.NotEmpty(t, identity)
	metadata := VM2APIIdentityMetadata(a)
	require.NotContains(t, metadata, "id_token")
	require.NotContains(t, metadata, "refresh_token")
	a.Credentials = metadata
	require.Equal(t, identity, ExclusiveUpstreamIdentity(a.Platform, a.Credentials, a.Type))
	require.Equal(t, "plus", sharedOpenAISubscriptionTier(a))
	a.Extra = map[string]any{AccountExecutionModeExtraKey: AccountExecutionModeVM2API, "vm2api_vm_id": "slot"}
	require.Equal(t, identity, ExclusiveUpstreamIdentity(a.Platform, a.Credentials, a.Type))
}
