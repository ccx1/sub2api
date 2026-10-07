//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestAnthropicSafeguardSkipsCustomPolicyAndPenalties(t *testing.T) {
	repo := &rateLimitAccountRepoStub{}
	svc := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
	account := &Account{ID: 701, Platform: PlatformAnthropic, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"custom_error_codes_enabled": true, "custom_error_codes": []any{float64(403)}}}
	for _, message := range []string{"This request was blocked by safe guard policy.", "THIS REQUEST WAS BLOCKED BY SAFEGUARD POLICY."} {
		body := []byte(message)
		require.Equal(t, ErrorPolicySkipped, svc.CheckErrorPolicy(context.Background(), account, 403, body))
		require.False(t, svc.HandleUpstreamError(context.Background(), account, 403, nil, body))
	}
	require.Zero(t, repo.setErrorCalls)
	require.Zero(t, repo.tempCalls)
	require.Equal(t, ErrorPolicyMatched, svc.CheckErrorPolicy(context.Background(), account, 403, []byte("organization access revoked")))
}

func TestAnthropicSafeguardScope(t *testing.T) {
	for _, tc := range []struct {
		platform string
		status   int
		body     string
		want     bool
	}{
		{PlatformAnthropic, 403, "This request was blocked by safeguard policy.", true},
		{PlatformAnthropic, http.StatusUnauthorized, "This request was blocked by safeguard policy.", false},
		{PlatformOpenAI, 403, "This request was blocked by safeguard policy.", false},
		{PlatformGemini, 403, "This request was blocked by safeguard policy.", false},
		{PlatformAnthropic, 403, "insufficient quota", false},
		{PlatformAnthropic, 403, "organization access revoked", false},
		{PlatformAnthropic, 403, "safeguard policy", false},
	} {
		require.Equal(t, tc.want, isAnthropicSafeguardPolicy403(&Account{Platform: tc.platform}, tc.status, []byte(tc.body)))
	}
	require.False(t, isAnthropicSafeguardPolicy403(nil, 403, []byte("This request was blocked by safeguard policy.")))
}
