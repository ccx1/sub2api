//go:build unit

package handler

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestCapacityRetryAfterOnlyPreservesTrustedShortHints(t *testing.T) {
	for _, tc := range []struct {
		name, value, want string
		cap               int
	}{
		{"short", "1", "1", 0}, {"at cap", "300", "300", 0}, {"over cap", "301", "", 0}, {"long overload", "86400", "", 0},
		{"configured cap", "61", "", 60}, {"configured boundary", "60", "60", 60},
		{"short date", time.Now().Add(20 * time.Second).UTC().Format(http.TimeFormat), "date", 300},
		{"long date", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat), "", 300},
		{"header injection", "1\r\nX-Secret: value", "", 0}, {"decimal", "1.5", "", 0}, {"too large", strconv.FormatUint(1<<40, 10), "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			cfg := &config.Config{}
			cfg.Gateway.RetryAfterMaxSeconds = tc.cap
			failure := &service.UpstreamFailoverError{StatusCode: 503, RequestScopedTransient: true, Reason: service.OpenAIUpstreamCapacityCode, ResponseHeaders: http.Header{"Retry-After": {tc.value}}}
			applyRateLimitRetryAfter(c, failure, cfg)
			want := tc.want
			if want == "date" {
				want = tc.value
			}
			require.Equal(t, want, c.Writer.Header().Get("Retry-After"))
		})
	}
}

func TestCapacityRetryAfterKeepsLocalAdmissionAndOrdinary429Contracts(t *testing.T) {
	for _, tc := range []struct {
		reason     service.GatewayFailureReason
		status     int
		hint, want string
	}{
		{service.ExcelBPSImageRequestBusyReason, 503, "600", "600"},
		{service.ExcelBPSImageBodyTooLargeReason, 413, "600", "600"},
		{"", 429, "86400", "300"}, {"", 503, "1", ""},
	} {
		t.Run(string(tc.reason)+strconv.Itoa(tc.status), func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			failure := &service.UpstreamFailoverError{StatusCode: tc.status, Reason: tc.reason, ResponseHeaders: http.Header{"Retry-After": {tc.hint}}}
			applyRateLimitRetryAfter(c, failure, &config.Config{})
			require.Equal(t, tc.want, c.Writer.Header().Get("Retry-After"))
		})
	}
}
