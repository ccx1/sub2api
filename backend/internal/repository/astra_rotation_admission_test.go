package repository

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAstraRotationSourceAuthenticationDoesNotPoisonSharedExit(t *testing.T) {
	s, _, proxies := rotationFixture(t, 3, "bad")
	proxies.nodes = proxies.nodes[:1]
	base := s.delegate
	s.delegate = gatewayPinDelegate{call: func(r *http.Request, p string, id int64, n int, f *tlsfingerprint.Profile) (*http.Response, error) {
		if id == 299 {
			return &http.Response{StatusCode: 401, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"error":{"code":"invalid_api_key"}}`))}, nil
		}
		return base.DoWithTLS(r, p, id, n, f)
	}}
	resp, err := s.Do(rotationTarget(t), "target", 300, 1)
	consumeAffinityResponse(t, resp, err)
	require.Len(t, proxies.requests, 2)
	require.Equal(t, int64(299), proxies.requests[0].SourceAccountID)
	require.Equal(t, int64(298), proxies.requests[1].SourceAccountID)
	require.Empty(t, proxies.requests[1].ExcludeProxyIDs, "an invalid source token does not invalidate the shared proxy")
}

func TestAstraRotationCancelledTargetDoesNotPoisonExit(t *testing.T) {
	s, _, _ := rotationFixture(t, 3, "bad")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	base := s.delegate
	s.delegate = gatewayPinDelegate{call: func(r *http.Request, p string, id int64, n int, f *tlsfingerprint.Profile) (*http.Response, error) {
		if id == 300 {
			cancel()
			return nil, context.Canceled
		}
		return base.DoWithTLS(r, p, id, n, f)
	}}
	_, err := s.Do(rotationTarget(t).WithContext(ctx), "target", 300, 1)
	require.ErrorIs(t, err, context.Canceled)
	pool := s.current(t.Context())
	require.Empty(t, pool.targetChecks)
	require.True(t, s.rotationCache.blockedUntil(300, "bad", "", time.Now()).IsZero())
}

func TestAstraRotationRequiredRejectsMidRequestPolicyChanges(t *testing.T) {
	for _, disableAt := range []int{2, 3, 4} {
		t.Run(string(rune('0'+disableAt)), func(t *testing.T) {
			s, calls, _ := rotationFixture(t, 3, "good")
			settings := config.AstraRoutingSettings{CookiePool: s.cfg.Gateway.CodexGatewayPin}
			reads := 0
			s.cfg.SetAstraRoutingLoader(func(context.Context) config.AstraRoutingSettings {
				reads++
				if reads >= disableAt {
					return config.AstraRoutingSettings{}
				}
				return settings
			})
			ctx := service.WithAstraBorrowingRequired(t.Context())
			_, err := s.Do(rotationTarget(t).WithContext(ctx), "", 300, 1)
			require.Error(t, err)
			require.Empty(t, *calls, "a skipped target proxy cannot silently become direct after settings change")
		})
	}
}
