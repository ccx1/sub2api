package service

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAstraProbeFailureReasonPreservesAccountFailures(t *testing.T) {
	for _, tc := range []struct {
		failure, detail, want string
	}{
		{OpenAICodexStateFailureAccountError, "expired token", "target_probe_auth_failed"},
		{OpenAICodexStateFailureRateLimited, "too many requests", "target_probe_rate_limited"},
		{OpenAICodexStateFailureRateLimited, "You exceeded your current quota", "target_probe_quota_exhausted"},
		{OpenAICodexStateFailureQuotaExhausted, "Quota exhausted", "target_probe_quota_exhausted"},
		{OpenAICodexStateFailureStreamError, "usage_limit_reached", "target_probe_quota_exhausted"},
		{OpenAICodexStateFailureModelUnsupported, "unsupported", "target_probe_unsupported"},
		{OpenAICodexStateFailureUnsupported, "BPS", "target_probe_unsupported"},
		{OpenAICodexStateFailureNetworkError, "proxy connect failed: authentication 401", "target_probe_failed"},
		{OpenAICodexStateFailureNetworkError, "proxy: insufficient_quota", "target_probe_failed"},
		{OpenAICodexStateFailureStreamError, "upstream connection lost", "target_probe_failed"},
	} {
		t.Run(tc.failure+tc.detail, func(t *testing.T) {
			result := &OpenAICodexStateProbeResult{Verdict: OpenAICodexStateInconclusive, Failure: tc.failure, Detail: tc.detail}
			require.Equal(t, tc.want, AstraProbeFailureReason(result))
			require.Equal(t, tc.want != "target_probe_failed", AstraProbeFailureNonRetryable(tc.want))
		})
	}
}

func TestAstraSourceHTTPFailureReasonUsesResponseStatus(t *testing.T) {
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{http.StatusUnauthorized, `{"error":{"message":"token expired"}}`, "source_probe_auth_failed"},
		{http.StatusTooManyRequests, `{"error":{"code":"rate_limit_exceeded"}}`, "source_probe_rate_limited"},
		{http.StatusTooManyRequests, `{"error":{"code":"insufficient_quota"}}`, "source_probe_quota_exhausted"},
		{http.StatusBadRequest, `{"error":{"code":"model_not_found"}}`, "source_probe_unsupported"},
		{http.StatusNotFound, `{"error":{"message":"route not found"}}`, ""},
		{http.StatusBadGateway, `{"error":{"message":"proxy authentication 401 failed"}}`, ""},
		{http.StatusBadRequest, `{"type":"response.failed","response":{"error":{"code":"token_expired"}}}`, "source_probe_auth_failed"},
		{http.StatusBadRequest, `{"type":"error","code":"invalid_api_key","message":"bad credential"}`, "source_probe_auth_failed"},
		{http.StatusBadRequest, `{"type":"response.failed","response":{"error":{"type":"insufficient_quota"}}}`, "source_probe_quota_exhausted"},
		{http.StatusBadRequest, `{"type":"error","error":{"type":"rate_limit_error"}}`, "source_probe_rate_limited"},
		{http.StatusBadRequest, `proxy authentication_error insufficient_quota`, ""},
		{http.StatusBadRequest, `{"output":"authentication_error insufficient_quota"}`, ""},
	} {
		require.Equal(t, tc.want, AstraSourceHTTPFailureReason(tc.status, []byte(tc.body)))
	}
	require.Equal(t, "source_probe_auth_failed", astraSourceTestFailureReason(errors.New("No access token available"), ""))
	require.Equal(t, "source_probe_quota_exhausted", astraSourceTestFailureReason(errors.New("Request failed: source_probe_quota_exhausted"), ""))
	require.Empty(t, astraSourceTestFailureReason(errors.New("proxy: authentication 401 failed"), ""))
}
