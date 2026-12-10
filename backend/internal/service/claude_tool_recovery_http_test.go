//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestClaudeToolRecoveryActualHTTPPreservesWireAndOnlyOneRetry(t *testing.T) {
	for _, compatibility := range []bool{false, true} {
		t.Run(map[bool]string{false: "native", true: "compatibility"}[compatibility], func(t *testing.T) {
			bad := recoveryTestSSE(t, "text", "msg_bad", toolMarkupFixture, "end_turn", 2935)
			good := recoveryTestSSE(t, "native", "msg_good", "", "tool_use", 23)
			var mu sync.Mutex
			var bodies []string
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Errorf("read request: %v", err)
					return
				}
				mu.Lock()
				bodies = append(bodies, string(body))
				attempt := len(bodies)
				mu.Unlock()
				if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" {
					t.Errorf("unexpected method/path: %s %s", r.Method, r.URL.Path)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if attempt == 1 {
					_, _ = io.WriteString(w, bad)
				} else {
					_, _ = io.WriteString(w, good)
				}
			}))
			defer upstream.Close()
			endpoint, _ := url.Parse(upstream.URL)
			transport := &claudeCancelHTTPUpstream{endpoint: endpoint}
			svc := newForwardPartialUsageServiceForTest(nil)
			svc.httpUpstream = transport
			account := claudeTextRecoveryTestAccount()
			account.Extra["anthropic_passthrough"] = compatibility
			gin.SetMode(gin.TestMode)
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(recoveryTestWire))
			parsed, err := ParseGatewayRequest(NewRequestBodyRef([]byte(recoveryTestWire)), PlatformAnthropic)
			require.NoError(t, err)
			result, err := svc.Forward(context.Background(), c, account, parsed)
			require.NoError(t, err)
			require.NotNil(t, result)
			require.EqualValues(t, 2, transport.calls.Load())
			mu.Lock()
			defer mu.Unlock()
			require.Len(t, bodies, 2)
			require.Equal(t, bodies[0], bodies[1])
			require.Contains(t, bodies[1], "toolu_prior")
			require.NotContains(t, bodies[1], "msg_bad")
			require.Equal(t, 23, result.Usage.OutputTokens)
			require.Len(t, result.ClaudeRecoveryAttempts, 1)
			require.Equal(t, 2935, result.ClaudeRecoveryAttempts[0].Usage.OutputTokens)
			require.NotContains(t, recorder.Body.String(), "msg_bad")
			require.Contains(t, recorder.Body.String(), "msg_good")
		})
	}
}
