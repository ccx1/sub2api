package repository

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAstraRotationTargetAccountFailuresDoNotChangeProxy(t *testing.T) {
	for _, tc := range []struct {
		status       int
		body, reason string
	}{
		{401, `{"error":{"code":"invalid_api_key"}}`, "target_probe_auth_failed"},
		{429, `{"error":{"code":"insufficient_quota"}}`, "target_probe_quota_exhausted"},
		{429, `{"error":{"code":"rate_limit_exceeded"}}`, "target_probe_rate_limited"},
		{200, "data: {\"type\":\"response.failed\",\"response\":{\"status\":\"failed\",\"error\":{\"code\":\"insufficient_quota\",\"message\":\"Quota exhausted\"}}}\n\n", "target_probe_quota_exhausted"},
		{200, "data: {\"type\":\"response.failed\",\"response\":{\"status\":\"failed\",\"error\":{\"code\":\"authentication_error\",\"message\":\"Rejected\"}}}\n\n", "target_probe_auth_failed"},
		{200, "data: {\"type\":\"response.failed\",\"response\":{\"status\":\"failed\",\"error\":{\"code\":\"rate_limit_exceeded\",\"message\":\"Busy\"}}}\n\n", "target_probe_rate_limited"},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			s, _, pool := rotationFixture(t, 3, "good")
			base := s.delegate
			s.delegate = gatewayPinDelegate{call: func(r *http.Request, p string, id int64, n int, f *tlsfingerprint.Profile) (*http.Response, error) {
				if id == 300 {
					return &http.Response{StatusCode: tc.status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
				}
				return base.DoWithTLS(r, p, id, n, f)
			}}
			_, err := s.Do(rotationTarget(t), "target", 300, 1)
			require.ErrorContains(t, err, tc.reason)
			require.Len(t, pool.requests, 1)
			require.True(t, s.rotationCache.blockedUntil(300, "bad", "", time.Now()).IsZero(), "account errors must not poison exit health")
		})
	}
}

func TestAstraRotationSourceAccountFailureStopsThatDonor(t *testing.T) {
	for _, streaming := range []bool{false, true} {
		t.Run(map[bool]string{false: "http auth", true: "stream quota"}[streaming], func(t *testing.T) {
			s, _, pool := rotationFixture(t, 3, "good")
			s.cfg.Gateway.CodexGatewayPin.SourceAccountIDs = []int64{299}
			reason := "source_probe_auth_failed"
			s.delegate = gatewayPinDelegate{call: func(*http.Request, string, int64, int, *tlsfingerprint.Profile) (*http.Response, error) {
				if streaming {
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader("data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"insufficient_quota\"}}}\n\n"))}, nil
				}
				return &http.Response{StatusCode: 401, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"error":{"code":"invalid_api_key"}}`))}, nil
			}}
			if streaming {
				reason = "source_probe_quota_exhausted"
			}
			err := s.PrepareAstraGateway(t.Context())
			require.ErrorContains(t, err, reason)
			require.Len(t, pool.requests, 1, "authentication/quota failure cannot burn all proxy attempts")
		})
	}
}

func TestAstraRotationPinnedWSRejectsChangedLease(t *testing.T) {
	s, calls, proxies := rotationFixture(t, 3, "bad")
	resp, err := s.Do(rotationTarget(t), "target", 300, 1)
	consumeAffinityResponse(t, resp, err)
	pinned := service.AstraPinnedRoute{AccountID: 300, Cookie: "bad", ProxyURL: "http://bad.proxy.test:8080"}
	require.NoError(t, s.ValidateAstraGatewayPinnedRoute(t.Context(), pinned))
	proxies.invalid = true
	before := len(*calls)
	require.ErrorIs(t, s.ValidateAstraGatewayPinnedRoute(t.Context(), pinned), service.ErrAstraProxyLeaseChanged)
	require.Len(t, *calls, before, "validation cannot silently rotate and continue the old WS response")
}

func TestAstraRotationRequiredCannotFallBackAfterPolicyChanges(t *testing.T) {
	for _, change := range []string{"disabled", "removed target", "rotation off"} {
		t.Run(change, func(t *testing.T) {
			s, calls, _ := rotationFixture(t, 3, "good")
			switch change {
			case "disabled":
				s.cfg.Gateway.CodexGatewayPin.Enabled = false
			case "removed target":
				s.cfg.Gateway.CodexGatewayPin.TargetAccountIDs = nil
			case "rotation off":
				s.cfg.Gateway.CodexGatewayPin.RotateNodes = false
			}
			ctx := service.WithAstraBorrowingRequired(t.Context())
			_, err := s.Do(rotationTarget(t).WithContext(ctx), "", 300, 1)
			require.ErrorIs(t, err, service.ErrAstraProxyLeaseChanged)
			_, _, _, err = s.CodexGatewayPinWSRequest(ctx, rotationTarget(t).Header, "", 300, 1)
			require.ErrorIs(t, err, service.ErrAstraProxyLeaseChanged)
			require.ErrorIs(t, s.ValidateAstraGatewayPinnedRoute(ctx, service.AstraPinnedRoute{AccountID: 300}), service.ErrAstraProxyLeaseChanged)
			require.Empty(t, *calls)
		})
	}
}

func TestAstraRotationDirectUsesExplicitBypassForBothProbeAndBusiness(t *testing.T) {
	s, _, proxies := rotationFixture(t, 1, "direct")
	proxies.nodes = []service.AstraSourceProxyLease{{ID: "direct", Identity: "direct", ExitIdentity: "direct", ExpiresAt: time.Now().Add(time.Minute)}}
	var used []int64
	s.delegate = gatewayPinDelegate{call: func(r *http.Request, p string, id int64, _ int, _ *tlsfingerprint.Profile) (*http.Response, error) {
		require.Empty(t, p)
		require.True(t, service.RegionalEgressBypassFromContext(r.Context()))
		used = append(used, id)
		if id == 299 {
			return pinResponse("__oailb=direct; Path=/; Secure; Max-Age=230"), nil
		}
		return pinResponse(""), nil
	}}
	resp, err := s.Do(rotationTarget(t), "target-own-proxy", 300, 1)
	consumeAffinityResponse(t, resp, err)
	require.Equal(t, []int64{299, 300, 300, 300}, used)
	require.Len(t, proxies.requests, 1)
}
