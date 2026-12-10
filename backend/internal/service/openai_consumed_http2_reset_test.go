//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"golang.org/x/net/http2"
)

type consumedHTTP2Upstream struct {
	HTTPUpstream
	client *http.Client
	target *url.URL
	calls  atomic.Int32
}

type consumedHTTP2FailedWriter struct {
	gin.ResponseWriter
	writes int
}

func (w *consumedHTTP2FailedWriter) Write([]byte) (int, error) {
	w.writes++
	return 0, io.ErrClosedPipe
}
func (w *consumedHTTP2FailedWriter) WriteString(string) (int, error) {
	w.writes++
	return 0, io.ErrClosedPipe
}

func (u *consumedHTTP2Upstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.calls.Add(1)
	next := req.Clone(req.Context())
	next.URL.Scheme, next.URL.Host = u.target.Scheme, u.target.Host
	next.Host = u.target.Host
	return u.client.Do(next)
}
func (u *consumedHTTP2Upstream) DoWithTLS(req *http.Request, p string, id int64, n int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, p, id, n)
}

func TestConsumedHTTP2PeerResetForwardSubmitsActualPOSTOnce(t *testing.T) {
	for _, mode := range []string{"before headers", "after headers", "after output", "after success", "after semantic failure", "failed downstream live context", "nonstream after headers"} {
		t.Run(mode, func(t *testing.T) {
			var posts, consumed atomic.Int32
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.ProtoMajor != 2 {
					t.Errorf("expected actual HTTP/2, got %s", r.Proto)
				}
				posts.Add(1)
				body, _ := io.ReadAll(r.Body)
				if len(body) > 0 {
					consumed.Add(1)
				}
				if mode != "before headers" {
					contentType := "text/event-stream"
					if mode == "nonstream after headers" {
						contentType = "application/json"
					}
					w.Header().Set("Content-Type", contentType)
					w.WriteHeader(200)
					switch mode {
					case "after output", "failed downstream live context":
						_, _ = io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\",\"output_index\":0,\"response\":{\"usage\":{\"input_tokens\":7,\"output_tokens\":2}}}\n\n")
					case "after success":
						_, _ = io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_done\",\"status\":\"completed\",\"output\":[],\"usage\":{\"input_tokens\":7,\"output_tokens\":2}}}\n\n")
					case "after semantic failure":
						_, _ = io.WriteString(w, "data: {\"type\":\"response.failed\",\"response\":{\"id\":\"resp_failed\",\"error\":{\"code\":\"context_length_exceeded\",\"message\":\"input exceeds context window\"}}}\n\n")
					}
					w.(http.Flusher).Flush()
				}
				panic(http.ErrAbortHandler)
			}))
			server.EnableHTTP2 = true
			server.StartTLS()
			defer server.Close()
			target, err := url.Parse(server.URL)
			require.NoError(t, err)
			upstream := &consumedHTTP2Upstream{client: server.Client(), target: target}
			c, rec, body, svc := newOpenAIResetRetryForward(t, upstream, nil)
			if mode == "nonstream after headers" {
				body = []byte(strings.Replace(string(body), `"stream":true`, `"stream":false`, 1))
			}
			ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
			defer cancel()
			c.Request = c.Request.WithContext(ctx)
			c.Set("ops_model", "gpt-5.5")
			var failedWriter *consumedHTTP2FailedWriter
			if mode == "failed downstream live context" {
				failedWriter = &consumedHTTP2FailedWriter{ResponseWriter: c.Writer}
				c.Writer = failedWriter
			}
			svc.toolCorrector = NewCodexToolCorrector()
			svc.cfg = &config.Config{}
			result, err := svc.Forward(ctx, c, newOpenAIResetRetryAccount(), body)
			require.EqualValues(t, 1, posts.Load())
			require.EqualValues(t, 1, consumed.Load())
			require.EqualValues(t, 1, upstream.calls.Load(), "已消费请求不能同账号或跨账号重放")
			if mode == "after success" {
				require.NoError(t, err)
				require.NotNil(t, result)
				require.Equal(t, 7, result.Usage.InputTokens)
				require.NotContains(t, rec.Body.String(), OpenAIUpstreamHTTP2StreamErrorCode)
				return
			}
			require.Error(t, err)
			var failover *UpstreamFailoverError
			require.NotErrorAs(t, err, &failover)
			if failedWriter != nil {
				require.NoError(t, ctx.Err(), "验证已知writer故障而非context取消")
				require.Equal(t, 1, failedWriter.writes, "reset后不能再次向已知断开的writer写终态")
				require.Empty(t, rec.Body.String())
				_, exists := GetOpsStreamError(c)
				require.False(t, exists, "下游已断开不能把随后RST计新SLA故障")
				require.NotNil(t, result)
				require.True(t, result.ClientDisconnect)
				require.True(t, result.ObservedUsageOnError)
				require.Equal(t, 7, result.Usage.InputTokens)
				return
			}
			if mode == "after semantic failure" {
				require.Contains(t, rec.Body.String(), "context_length_exceeded")
				require.NotContains(t, rec.Body.String(), "execution status is unknown")
				return
			}
			require.Contains(t, rec.Body.String(), OpenAIUpstreamHTTP2StreamErrorCode)
			require.NotContains(t, rec.Body.String(), "stream ID")
			marker, exists := GetOpsStreamError(c)
			require.True(t, exists)
			require.True(t, marker.CountTowardsSLA)
			require.Equal(t, 0, c.GetInt(OpsUpstreamStatusCodeKey))
			if mode == "after output" {
				require.Equal(t, 200, rec.Code)
				require.Contains(t, rec.Body.String(), "partial")
				require.Equal(t, 1, strings.Count(rec.Body.String(), "event: response.failed"))
				require.NotContains(t, rec.Body.String(), "event:error")
				var terminal gjson.Result
				terminals := 0
				for _, line := range strings.Split(rec.Body.String(), "\n") {
					if !strings.HasPrefix(line, "data:") {
						continue
					}
					event := gjson.Parse(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
					if event.Get("type").String() == "response.failed" {
						terminal = event
						terminals++
					}
				}
				require.Equal(t, 1, terminals)
				require.Equal(t, "failed", terminal.Get("response.status").String())
				require.Equal(t, OpenAIUpstreamHTTP2StreamErrorCode, terminal.Get("response.error.code").String())
				require.NotEmpty(t, terminal.Get("response.id").String())
				require.Equal(t, "gpt-5.5", terminal.Get("response.model").String())
				require.NotNil(t, result)
				require.True(t, result.ObservedUsageOnError)
				require.Equal(t, 7, result.Usage.InputTokens)
			} else {
				require.Equal(t, 502, rec.Code)
				require.True(t, gjson.Valid(rec.Body.String()))
			}
		})
	}
}

func TestConsumedHTTP2PeerResetRequiresTypedTransportEvidence(t *testing.T) {
	typed := http2.StreamError{StreamID: 1, Code: http2.ErrCodeInternal, Cause: errors.New("received from peer")}
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"typed peer", typed, true}, {"wrapped", fmt.Errorf("transport: %w", typed), true},
		{"text imitation", errors.New(typed.Error()), false}, {"typed local", http2.StreamError{StreamID: 1, Code: http2.ErrCodeInternal}, false},
		{"semantic envelope", &UpstreamFailoverError{ResponseBody: []byte(typed.Error())}, false}, {"cancellation", context.Canceled, false},
	} {
		t.Run(tc.name, func(t *testing.T) { require.Equal(t, tc.want, isOpenAIConsumedHTTP2PeerReset(tc.err)) })
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(ctx)
	err, handled := terminateOpenAIConsumedHTTP2PeerReset(ctx, c, newOpenAIResetRetryAccount(), typed)
	require.True(t, handled)
	require.Error(t, err)
	require.False(t, c.Writer.Written())
	_, exists := GetOpsStreamError(c)
	require.False(t, exists, "取消后的reset不计为额外SLA故障")
}
