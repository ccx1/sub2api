//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type bufferedLimitTrackingBody struct {
	io.Reader
	closed bool
}

func (b *bufferedLimitTrackingBody) Close() error {
	b.closed = true
	return nil
}

func TestBufferedCompatCumulativeLimitPreservesUsageWithoutReplay(t *testing.T) {
	for _, route := range []string{"/v1/messages", "/v1/chat/completions"} {
		t.Run(route, func(t *testing.T) {
			created := `{"type":"response.created","response":{"id":"resp_limit","usage":{"input_tokens":17,"output_tokens":3}}}`
			longDelta := fmt.Sprintf(`{"type":"response.output_text.delta","output_index":0,"delta":%q}`, strings.Repeat("x", 600))
			stream := bufferedItemsSSE(created, longDelta, longDelta, bufferedHostedItemsCompleted)
			body := &bufferedLimitTrackingBody{Reader: strings.NewReader(stream)}
			upstream := &httpUpstreamRecorder{resp: &http.Response{
				StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: body,
			}}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			svc.cfg.Gateway.UpstreamResponseReadMaxBytes = 1000
			rec, c, _ := newPreContentContext()
			c.Request.URL.Path = route
			request := bufferedHostedItemsMessagesBody
			var result *OpenAIForwardResult
			var err error
			if route == "/v1/messages" {
				result, err = svc.ForwardAsAnthropic(context.Background(), c, bufferedHostedItemsOAuthAccount(), []byte(request), "", "")
			} else {
				request = bufferedHostedItemsChatBody
				result, err = svc.ForwardAsChatCompletions(context.Background(), c, bufferedHostedItemsOAuthAccount(), []byte(request), "", "")
			}
			require.ErrorIs(t, err, ErrUpstreamResponseBodyTooLarge)
			var failover *UpstreamFailoverError
			require.False(t, errors.As(err, &failover))
			require.NotNil(t, result)
			require.Equal(t, 17, result.Usage.InputTokens)
			require.Equal(t, 3, result.Usage.OutputTokens)
			require.False(t, result.Usage.CacheReadKnown)
			require.Equal(t, http.StatusBadGateway, rec.Code)
			require.Contains(t, rec.Body.String(), "Upstream response too large")
			require.Len(t, upstream.requests, 1)
			require.True(t, body.closed)
		})
	}
}

func TestBufferedCompatCumulativeLimitAllowsExactBoundary(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stream := bufferedItemsSSE(bufferedHostedItemsCreated, bufferedHostedItemsMessageDone, bufferedHostedItemsCompleted)
	for _, delta := range []int64{0, -1} {
		svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig()}
		svc.cfg.Gateway.UpstreamResponseReadMaxBytes = int64(len(stream)) + delta
		_, c, _ := newPreContentContext()
		response, _, _, _, err := svc.readOpenAICompatBufferedTerminal(bufferedHostedItemsSSEResponse(stream), c, bufferedHostedItemsOAuthAccount(), "test", "")
		if delta == 0 {
			require.NoError(t, err)
			require.NotNil(t, response)
		} else {
			require.ErrorIs(t, err, ErrUpstreamResponseBodyTooLarge)
		}
	}
}
