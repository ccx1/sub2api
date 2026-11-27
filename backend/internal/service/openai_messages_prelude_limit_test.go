//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const messagesPreludeCreated = `data: {"type":"response.created","response":{"id":"resp_limit","object":"response","model":"gpt-5.4","status":"in_progress","output":[],"usage":{"input_tokens":17,"output_tokens":3,"total_tokens":20}}}` + "\n\n"
const messagesPreludeCompleted = `data: {"type":"response.completed","response":{"id":"resp_limit","object":"response","model":"gpt-5.4","status":"completed","output":[],"usage":{"input_tokens":25,"output_tokens":10,"total_tokens":35}}}` + "\n\n"
const messagesPreludeArguments = `data: {"type":"response.function_call_arguments.delta","output_index":0,"delta":"{}"}` + "\n\n"

func messagesPreludeToolStarts(count int) string {
	var stream strings.Builder
	for i := 0; i < count; i++ {
		fmt.Fprintf(&stream, "data: {\"type\":\"response.output_item.added\",\"output_index\":%d,\"item\":{\"id\":\"fc_%d\",\"type\":\"function_call\",\"call_id\":\"call_%d\",\"name\":\"%s\",\"arguments\":\"\"}}\n\n", i, i, i, strings.Repeat("tool", 32))
	}
	return stream.String()
}

func runMessagesPrelude(t *testing.T, cfg *config.Config, stream string, before func(*gin.Context)) (*httptest.ResponseRecorder, *gin.Context, *OpenAIForwardResult, error) {
	t.Helper()
	rec, c, body := newPreContentContext()
	if before != nil {
		before(c)
	}
	upstream := &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(stream)),
	}}
	svc := &OpenAIGatewayService{cfg: cfg, httpUpstream: upstream, responseHeaderFilter: compileResponseHeaderFilter(cfg)}
	result, err := svc.ForwardAsAnthropic(context.Background(), c, rawChatCompletionsTestAccount(), body, "", "")
	return rec, c, result, err
}

func TestOpenAIMessagesPreludeLimitStopsAccumulatedToolStarts(t *testing.T) {
	for _, interval := range []int{0, 2} {
		for _, ping := range []bool{false, true} {
			t.Run(fmt.Sprintf("interval=%d/ping=%t", interval, ping), func(t *testing.T) {
				cfg := rawChatCompletionsTestConfig()
				cfg.Gateway.StreamDataIntervalTimeout = interval
				cfg.Gateway.SSEQueueMaxBytes = 1024
				before := func(c *gin.Context) {
					if ping {
						setSSEHeaders(c)
						_, err := io.WriteString(c.Writer, "event: ping\ndata: {\"type\":\"ping\"}\n\n")
						require.NoError(t, err)
						c.Writer.Flush()
					}
				}
				rec, _, result, err := runMessagesPrelude(t, cfg, messagesPreludeCreated+messagesPreludeToolStarts(40)+messagesPreludeCompleted, before)
				require.ErrorIs(t, err, errOpenAIFirstOutputStageLimit)
				var failover *UpstreamFailoverError
				require.False(t, errors.As(err, &failover), "a resource limit must not replay upstream work")
				require.NotNil(t, result)
				require.Equal(t, 17, result.Usage.InputTokens)
				require.Equal(t, 3, result.Usage.OutputTokens)
				require.False(t, result.ClientDisconnect)
				require.Contains(t, rec.Body.String(), "prelude staging limit exceeded")
				require.NotContains(t, rec.Body.String(), "event: message_start")
				require.NotContains(t, rec.Body.String(), "event: content_block_start")
				if ping {
					require.Equal(t, http.StatusOK, rec.Code)
					require.Contains(t, rec.Body.String(), "event: error")
				} else {
					require.Equal(t, http.StatusBadGateway, rec.Code)
				}
			})
		}
	}
}

func TestOpenAIMessagesPreludeLimitAcceptsExactPublicPreludeSize(t *testing.T) {
	stream := messagesPreludeCreated + messagesPreludeToolStarts(1) + messagesPreludeArguments + messagesPreludeCompleted
	cfg := rawChatCompletionsTestConfig()
	cfg.Gateway.SSEQueueMaxBytes = 8192
	control, _, _, err := runMessagesPrelude(t, cfg, stream, nil)
	require.NoError(t, err)
	preludeBytes := strings.Index(control.Body.String(), "event: content_block_delta")
	require.Positive(t, preludeBytes)
	for _, limit := range []int{preludeBytes, preludeBytes - 1} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			cfg.Gateway.SSEQueueMaxBytes = int64(limit)
			rec, _, result, err := runMessagesPrelude(t, cfg, stream, nil)
			if limit < preludeBytes {
				require.ErrorIs(t, err, errOpenAIFirstOutputStageLimit)
				require.NotContains(t, rec.Body.String(), "event: message_start")
				return
			}
			require.NoError(t, err)
			require.Equal(t, control.Body.String(), rec.Body.String())
			require.Equal(t, 25, result.Usage.InputTokens)
			require.Equal(t, 10, result.Usage.OutputTokens)
		})
	}
}

func TestOpenAIMessagesPreludeLimitDoesNotAccumulateAfterOutput(t *testing.T) {
	cfg := rawChatCompletionsTestConfig()
	cfg.Gateway.SSEQueueMaxBytes = 1024
	text := `data: {"type":"response.output_text.delta","output_index":0,"content_index":0,"delta":"partial"}` + "\n\n"
	rec, _, result, err := runMessagesPrelude(t, cfg, messagesPreludeCreated+text+messagesPreludeToolStarts(40)+messagesPreludeCompleted, nil)
	require.NoError(t, err)
	require.Contains(t, rec.Body.String(), `"text":"partial"`)
	require.Contains(t, rec.Body.String(), "call_39")
	require.Equal(t, 10, result.Usage.OutputTokens)
	require.False(t, result.ClientDisconnect)
}

func TestOpenAIMessagesPreludeLimitPartialCommitNeverReplays(t *testing.T) {
	cfg := rawChatCompletionsTestConfig()
	cfg.Gateway.SSEQueueMaxBytes = 1024
	rec, _, result, err := runMessagesPrelude(t, cfg, messagesPreludeCreated+messagesPreludeToolStarts(1)+messagesPreludeArguments+messagesPreludeCompleted, func(c *gin.Context) {
		c.Writer = &openAICompatFailingWriter{ResponseWriter: c.Writer, failAfter: 1}
	})
	var failover *UpstreamFailoverError
	require.False(t, errors.As(err, &failover))
	require.Contains(t, rec.Body.String(), "event: message_start")
	require.NotNil(t, result)
	require.True(t, result.ClientDisconnect)
	require.Equal(t, 25, result.Usage.InputTokens)
	require.Equal(t, 10, result.Usage.OutputTokens)
}
