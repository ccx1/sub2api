//go:build unit

package service

import (
	"context"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"net/http"
	"testing"
)

const upstreamSessionBlockedBody = `{"error":{"code":"session_blocked_by_cyber_policy","message":"This session is blocked; please start a new session","type":"permission_error"}}`

func TestUpstreamSessionBlockedNeverPenalizesCredential(t *testing.T) {
	for _, kind := range []string{AccountTypeAPIKey, AccountTypeOAuth} {
		repo := &rateLimitAccountRepoStub{}
		counter := &openAI403CounterCacheStub{counts: []int64{openAI403DisableThreshold}}
		rate := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
		rate.SetOpenAI403CounterCache(counter)
		a := &Account{ID: 551, Platform: PlatformOpenAI, Type: kind, Credentials: map[string]any{"custom_error_codes_enabled": true, "custom_error_codes": []any{float64(http.StatusForbidden)}}}
		gateway := &OpenAIGatewayService{rateLimitService: rate}
		for i := 0; i < 5; i++ {
			require.Equal(t, ErrorPolicySkipped, rate.CheckErrorPolicy(context.Background(), a, http.StatusForbidden, []byte(upstreamSessionBlockedBody)))
			require.False(t, rate.HandleUpstreamError(context.Background(), a, http.StatusForbidden, nil, []byte(upstreamSessionBlockedBody)))
			require.False(t, gateway.handleOpenAIAccountUpstreamError(context.Background(), a, http.StatusForbidden, nil, []byte(upstreamSessionBlockedBody)))
		}
		require.Zero(t, repo.setErrorCalls)
		require.Zero(t, repo.tempCalls)
		require.Len(t, counter.counts, 1)
		require.False(t, gateway.shouldFailoverOpenAIUpstreamResponse(a, 502, "", []byte(upstreamSessionBlockedBody)))
		require.False(t, shouldFailoverOpenAIPassthroughResponse(a, 502, []byte(upstreamSessionBlockedBody)))
	}
}

func TestUpstreamSessionBlockedRequiresExactErrorCode(t *testing.T) {
	for _, body := range []string{`{"error":{"code":"cyber_policy"}}`, `{"error":{"code":"account_deactivated","message":"session_blocked_by_cyber_policy"}}`, `{"input":{"error":{"code":"session_blocked_by_cyber_policy"}}}`} {
		require.False(t, isOpenAIUpstreamSessionBlocked([]byte(body)))
	}
}
