//go:build unit

package service

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type contextRejectionLoopbackUpstream struct {
	HTTPUpstream
	client *http.Client
	target *url.URL
}

func (u *contextRejectionLoopbackUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	request := req.Clone(req.Context())
	endpoint := *req.URL
	endpoint.Scheme, endpoint.Host = u.target.Scheme, u.target.Host
	request.URL = &endpoint
	request.Host = u.target.Host
	return u.client.Do(request)
}

func TestChatContextRejectionActualHTTP(t *testing.T) {
	for _, stream := range []bool{false, true} {
		for _, custom := range []bool{false, true} {
			t.Run(fmt.Sprintf("stream=%t/custom=%t", stream, custom), func(t *testing.T) {
				var calls atomic.Int32
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					require.Equal(t, "/v1/responses", r.URL.Path)
					payload, err := io.ReadAll(r.Body)
					require.NoError(t, err)
					require.True(t, gjson.GetBytes(payload, "stream").Bool())
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, buildContextLengthFailedSSE())
				}))
				defer upstream.Close()
				target, err := url.Parse(upstream.URL)
				require.NoError(t, err)
				body := []byte(fmt.Sprintf(`{"model":"gpt-5.4","messages":[{"role":"user","content":"task"}],"stream":%t}`, stream))
				writer := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(writer)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
				if custom {
					bindPassthroughRule(c, PlatformOpenAI, []string{"context_length_exceeded"}, http.StatusUnprocessableEntity)
				}
				svc := &OpenAIGatewayService{cfg: structuredInputRetryTestConfig(),
					httpUpstream: &contextRejectionLoopbackUpstream{client: upstream.Client(), target: target}}
				result, forwardErr := svc.ForwardAsChatCompletions(c.Request.Context(), c, structuredInputRetryTestAccount(), body, "", "")
				require.ErrorIs(t, forwardErr, errGatewayContextRejection)
				require.NotNil(t, result)
				require.True(t, result.SLAExcluded)
				require.True(t, result.ObservedUsageOnError)
				require.Equal(t, 100000, result.Usage.InputTokens)
				require.True(t, IsOpsRequestScopedError(c))
				require.Equal(t, http.StatusOK, c.GetInt(OpsContextRejectionStatusKey))
				require.EqualValues(t, 1, calls.Load())
				if custom {
					require.Equal(t, http.StatusUnprocessableEntity, writer.Code)
					require.Contains(t, forwardErr.Error(), "passthrough")
				} else {
					require.Equal(t, http.StatusBadRequest, writer.Code)
				}
				require.Equal(t, "context_length_exceeded", gjson.Get(writer.Body.String(), "error.code").String())
			})
		}
	}
}

func TestExplicitContextWindowErrorRejectsEchoAndAmbiguity(t *testing.T) {
	for _, payload := range []string{
		`{"input":"context_length_exceeded"}`,
		`{"output":[{"text":"Your input exceeds the context window of this model. Please adjust your input and try again."}]}`,
		`{"error":{"code":"permission_denied","message":"Your input exceeds the context window of this model. Please adjust your input and try again."}}`,
		`{"error":{"type":"rate_limit_error","message":"Your input exceeds the context window of this model. Please adjust your input and try again."}}`,
		`{"error":{"message":"possibly context too long"}}`,
		`not-json`,
	} {
		require.False(t, explicitContextWindowError([]byte(payload)), payload)
	}
	for _, code := range []string{"context_length_exceeded", "context_too_large"} {
		payload := []byte(fmt.Sprintf(`{"type":"response.failed","response":{"error":{"code":%q}}}`, code))
		require.True(t, explicitContextWindowError(payload))
		require.True(t, IsUpstreamContextRejection(502, payload))
		require.False(t, IsUpstreamContextRejection(401, payload))
		require.False(t, IsUpstreamContextRejection(429, payload))
	}
	// 普通字段里的相似文本不能越过明确鉴权、权限或限流分类。
	require.False(t, explicitContextWindowError([]byte(strings.Repeat(" ", 3))))
}
