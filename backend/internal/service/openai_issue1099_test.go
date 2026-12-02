//go:build unit

package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestIssue1099StreamQuotaContextGuards(t *testing.T) {
	for _, mode := range []string{"portable", "no_replay", "owner", "anchor", "turn_state", "cached_turn_state", "preferred_connection", "committed", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			c.Request.Header.Set("Session-Id", "fixture1099-guards")
			SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
			conn := &openAIWSCaptureConn{events: [][]byte{[]byte(`{"type":"error","status_code":429,"error":{"type":"usage_limit_reached"}}`)}}
			dialer := &wsSSETestDialer{conn: conn}
			s := wsSSETestService(t, dialer, wsSSEGuardHTTPUpstream())
			ctx := context.Background()
			switch mode {
			case "owner":
				ctx = context.WithValue(ctx, openAIAgentRecoveryContextKey{}, &openAIAgentRecoveryRequest{owner: &openAIAgentRecoveryBinding{accountID: 1}})
			case "no_replay":
				ctx = context.WithValue(ctx, openAIAgentRecoveryContextKey{}, &openAIAgentRecoveryRequest{omittedHistory: true})
			case "anchor":
				ctx = context.WithValue(ctx, codexWSAnchorContextKey{}, &codexWSAnchorTurn{expires: time.Now().Add(time.Minute)})
			case "turn_state":
				c.Request.Header.Set(openAIWSTurnStateHeader, "state-A")
			case "cached_turn_state", "preferred_connection":
				scope, _ := resolveOpenAIWSExecutionScope(c, []byte(wsSSETestRequest), getAPIKeyIDFromContext(c))
				require.NotEmpty(t, scope)
				if mode == "cached_turn_state" {
					s.getOpenAIWSStateStore().BindSessionTurnState(0, scope, "state-A", time.Minute)
				} else {
					s.getOpenAIWSStateStore().BindSessionConn(0, scope, "conn-A", time.Minute)
				}
			case "committed":
				c.Writer.WriteHeaderNow()
			case "cancel":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			c.Request = c.Request.WithContext(ctx)
			raw := []byte(wsSSETestRequest)
			_, err := s.Forward(ctx, c, wsSSETestAccount(), raw)
			require.Equal(t, ctx.Err(), c.Request.Context().Err(), "attempt cleanup must not cancel the Gin request's parent lifecycle")
			require.Equal(t, wsSSETestRequest, string(raw), "client source must remain immutable")
			var replay *UpstreamFailoverError
			require.Equal(t, mode == "portable", errors.As(err, &replay), "ISSUE1099_CONTEXT_GUARD: %s: %v", mode, err)
		})
	}
}

func TestIssue1099StreamQuotaStatusEvidence(t *testing.T) {
	for _, raw := range []string{
		`{"type":"error","status_code":500,"error":{"type":"usage_limit_reached"}}`,
		`{"type":"response.failed","response":{"error":{"type":"usage_limit_reached","status":401}}}`,
		`{"type":"error","status_code":"429","error":{"type":"usage_limit_reached"}}`,
	} {
		require.False(t, openAIWSStreamQuotaReplayStatus([]byte(raw)))
	}
	require.True(t, openAIWSStreamQuotaReplayStatus([]byte(`{"type":"response.failed","response":{"status":"failed","error":{"type":"usage_limit_reached"}}}`)))
}

func TestRanxiStreamQuotaControlMetadataIsBounded(t *testing.T) {
	for _, mode := range []string{"buffered", "count_overflow", "bytes_overflow", "unknown", "created"} {
		t.Run(mode, func(t *testing.T) {
			before := []string{`{"type":"codex.rate_limits","rate_limits":{"primary":{"used_percent":100}}}`}
			switch mode {
			case "count_overflow":
				before = make([]string, openAIWSSSEMetadataMaxEvents+1)
				for i := range before {
					before[i] = `{"type":"codex.response.metadata","fixture":true}`
				}
			case "bytes_overflow":
				before = []string{`{"type":"codex.response.metadata","fixture":"` + strings.Repeat("x", openAIWSSSEMetadataMaxBytes) + `"}`}
			case "unknown":
				before = []string{`{"type":"fixture.unknown","fixture":true}`}
			case "created":
				before = []string{`{"type":"response.created","response":{"id":"resp_A"}}`}
			}
			events := append(before, `{"type":"error","status_code":429,"error":{"type":"usage_limit_reached"}}`)
			writer, c, _, _, err := ranxiWSQuotaForward(t, events)
			var retry *UpstreamFailoverError
			require.Equal(t, mode == "buffered", errors.As(err, &retry))
			require.Equal(t, mode != "buffered", c.Writer.Written())
			if mode == "buffered" {
				require.Empty(t, writer.Body.String(), "A control events must not leak into B's response")
			}
		})
	}
}

func TestRanxiStreamControlMetadataSuccessOrder(t *testing.T) {
	first := `{"type":"codex.rate_limits","fixture":"first"}`
	second := `{"type":"codex.response.metadata","fixture":"second"}`
	completed := `{"type":"response.completed","response":{"id":"resp_success","status":"completed","model":"gpt-5.1","output":[],"usage":{"input_tokens":1,"output_tokens":1}}}`
	writer, _, result, _, err := ranxiWSQuotaForward(t, []string{first, second, completed})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, 1, result.Usage.InputTokens)
	frames := ranxiWSQuotaSSEMessages(t, writer.Body.String())
	require.Len(t, frames, 3)
	require.JSONEq(t, first, frames[0])
	require.JSONEq(t, second, frames[1])
	require.JSONEq(t, completed, frames[2])
}
