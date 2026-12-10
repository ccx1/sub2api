//go:build unit

package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestBPSRetryAfterKeepsLocalAdmissionAndBoundsUpstream429(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		reason     service.GatewayFailureReason
		hint, want string
		cap        int
	}{
		{name: "local_busy", status: 503, reason: service.ExcelBPSImageRequestBusyReason, hint: "1", want: "1"},
		{name: "local_body_limit_explicit_hint", status: 413, reason: service.ExcelBPSImageBodyTooLargeReason, hint: "1", want: "1"},
		{name: "local_body_limit_no_invented_hint", status: 413, reason: service.ExcelBPSImageBodyTooLargeReason},
		{name: "generic_503_ignored", status: 503, hint: "1"},
		{name: "generic_413_ignored", status: 413, hint: "1"},
		{name: "generic_429_clamped", status: 429, hint: "999999", want: "300"},
		{name: "bps_429_clamped", status: 429, reason: service.ExcelBPSRateLimitedReason, hint: "86400", want: "300"},
		{name: "bps_429_configured_cap", status: 429, reason: service.ExcelBPSRateLimitedReason, hint: "86400", want: "60", cap: 60},
		{name: "bps_429_untrusted_window", status: 429, reason: service.ExcelBPSRateLimitedReason, hint: "999999"},
		{name: "bps_429_malformed", status: 429, reason: service.ExcelBPSRateLimitedReason, hint: "soon"},
		{name: "bps_429_header_injection", status: 429, reason: service.ExcelBPSRateLimitedReason, hint: "1\r\nInjected: true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			failure := &service.UpstreamFailoverError{StatusCode: tc.status, Reason: tc.reason, ResponseHeaders: http.Header{"Retry-After": {tc.hint}}}
			cfg := &config.Config{}
			cfg.Gateway.RetryAfterMaxSeconds = tc.cap
			applyRateLimitRetryAfter(c, failure, cfg)
			require.Equal(t, tc.want, c.Writer.Header().Get("Retry-After"))
		})
	}
}

func TestBPSRetryAfterPreservesDateWindowValidation(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	require.True(t, safeBPSRetryAfter(now.Add(time.Hour).Format(http.TimeFormat), now))
	require.False(t, safeBPSRetryAfter(now.Add(8*24*time.Hour).Format(http.TimeFormat), now))
	require.False(t, safeBPSRetryAfter("4294967296", now))
}
