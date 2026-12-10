package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCompositeHTTPResponseOwnerIsolation(t *testing.T) {
	ctx := context.Background()
	pool := WithCompositeCandidatePlatforms(ctx, []string{PlatformDeepseek, PlatformKimi})
	store := NewOpenAIWSStateStore(&stubGatewayCache{})
	s := &OpenAIGatewayService{openaiWSStateStore: store}
	require.NoError(t, store.BindHTTPResponseOwner(ctx, 12, "resp_owner", 71, 72, time.Hour))
	for _, test := range []struct {
		scope     context.Context
		user, key int64
		allowed   bool
	}{
		{pool, 71, 72, true}, {pool, 71, 73, false}, {pool, 81, 72, false},
		{ctx, 71, 73, true}, {ctx, 81, 72, false},
	} {
		allowed, err := s.ValidateOpenAIHTTPResponseOwner(test.scope, 12, "resp_owner", test.user, test.key)
		require.NoError(t, err)
		require.Equal(t, test.allowed, allowed)
	}
}

func TestCompositeHTTPPointerRequiresBoundNativeProducer(t *testing.T) {
	base := WithCompositeCandidatePlatforms(context.Background(), []string{PlatformDeepseek, PlatformKimi})
	store := NewOpenAIWSStateStore(&stubGatewayCache{})
	s := &OpenAIGatewayService{openaiWSStateStore: store}
	require.NoError(t, store.BindHTTPResponseOwner(base, 12, "resp_bound", 71, 72, time.Hour))
	require.NoError(t, store.BindResponseAccount(base, 12, "resp_bound", 33, time.Hour))
	for _, tc := range []struct {
		platform, protocol, kind, pointer string
		account, key                      int64
		allowed                           bool
	}{
		{PlatformDeepseek, APIProtocolResponses, AccountTypeAPIKey, "resp_bound", 33, 72, true},
		{PlatformKimi, APIProtocolResponses, AccountTypeAPIKey, "resp_bound", 33, 72, true},
		{PlatformDeepseek, APIProtocolChatCompletions, AccountTypeAPIKey, "resp_bound", 33, 72, false},
		{PlatformDeepseek, APIProtocolResponses, AccountTypeOAuth, "resp_bound", 33, 72, false},
		{PlatformDeepseek, APIProtocolResponses, AccountTypeAPIKey, "resp_bound", 34, 72, false},
		{PlatformDeepseek, APIProtocolResponses, AccountTypeAPIKey, "resp_missing", 33, 72, false},
		{PlatformDeepseek, APIProtocolResponses, AccountTypeAPIKey, "resp_bound", 33, 73, false},
	} {
		account := &Account{ID: tc.account, Platform: tc.platform, Type: tc.kind, Credentials: map[string]any{"api_protocol": tc.protocol, "account_mode": AccountModePayG}}
		scope := context.WithValue(base, openAIAgentRecoveryContextKey{}, &openAIAgentRecoveryRequest{httpResponsePointer: true, groupID: 12, userID: 71, keyID: tc.key, model: "test-model", previousResponseID: tc.pointer})
		err := s.checkOpenAIAgentRecoveryAccount(scope, account)
		if tc.allowed {
			require.NoError(t, err, tc)
		} else {
			require.Error(t, err, tc)
		}
	}
}
