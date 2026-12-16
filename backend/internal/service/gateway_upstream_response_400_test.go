//go:build unit

package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const genericAnthropic400 = `{"type":"error","error":{"type":"invalid_request_error","message":"The request could not be processed. Please check the request parameters."}}`

func TestShouldFailoverOn400GenericUnprocessableRequest(t *testing.T) {
	svc := &GatewayService{}
	for name, body := range map[string]string{
		"anthropic":                    genericAnthropic400,
		"bare upstream request failed": `{"error":{"code":"upstream_error","message":"Upstream request failed","type":"invalid_request_error"}}`,
		"lowercase":                    strings.ToLower(genericAnthropic400),
		"nested":                       `{"error":{"message":"{\"error\":{\"message\":\"The request could not be processed. Please check the request parameters.\"}}"}}`,
	} {
		t.Run(name, func(t *testing.T) { require.True(t, svc.shouldFailoverOn400([]byte(body))) })
	}
	for name, body := range map[string]string{
		"max tokens":              `{"error":{"message":"max_tokens: 9999999 > 64000"}}`,
		"invalid model":           `{"error":{"message":"model: unknown model id"}}`,
		"same message wrong code": `{"error":{"code":"invalid_request_error","message":"Upstream request failed","type":"invalid_request_error"}}`,
		"diagnostic suffix":       `{"error":{"code":"upstream_error","message":"Upstream request failed: invalid field"}}`,
		"wrong type":              `{"error":{"code":"upstream_error","message":"Upstream request failed","type":"content_filter"}}`,
		"with param":              `{"error":{"code":"upstream_error","message":"Upstream request failed","param":"model"}}`,
		"with detail":             `{"error":{"code":"upstream_error","message":"Upstream request failed","details":{"reason":"unsupported option"}}}`,
		"envelope detail":         `{"error":{"code":"upstream_error","message":"Upstream request failed"},"detail":"invalid field"}`,
		"empty":                   "", "missing message": `{"error":{"type":"invalid_request_error"}}`,
	} {
		t.Run(name, func(t *testing.T) { require.False(t, svc.shouldFailoverOn400([]byte(body))) })
	}
}

type anthropic400ContractUpstream struct {
	anthropicHTTPUpstreamRecorder
	calls int
}

func (u *anthropic400ContractUpstream) Do(req *http.Request, proxy string, id int64, concurrency int) (*http.Response, error) {
	u.calls++
	return u.anthropicHTTPUpstreamRecorder.Do(req, proxy, id, concurrency)
}

func (u *anthropic400ContractUpstream) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxy, id, concurrency)
}

func TestAnthropic400ForwardPreservesOptInAndContextPriority(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		for _, tc := range []struct {
			name, body   string
			wantFailover bool
		}{
			{"generic", genericAnthropic400, enabled},
			{"parameter", `{"error":{"message":"max_tokens: 9999999 > 64000"}}`, false},
			{"context", `{"error":{"code":"context_length_exceeded","message":"The request could not be processed: prompt is too long"}}`, false},
		} {
			t.Run(fmt.Sprintf("%s/enabled=%t", tc.name, enabled), func(t *testing.T) {
				upstream := &anthropic400ContractUpstream{anthropicHTTPUpstreamRecorder: anthropicHTTPUpstreamRecorder{resp: &http.Response{
					StatusCode: 400, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(tc.body)),
				}}}
				svc := newForwardPartialUsageServiceForTest(&upstream.anthropicHTTPUpstreamRecorder)
				svc.httpUpstream, svc.cfg.Gateway.FailoverOn400 = upstream, enabled
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
				body := []byte(`{"model":"claude-sonnet-4-5","max_tokens":32,"stream":false,"messages":[{"role":"user","content":"fixture"}]}`)
				parsed, err := ParseGatewayRequest(NewRequestBodyRef(body), PlatformAnthropic)
				require.NoError(t, err)
				result, err := svc.Forward(context.Background(), c, newAnthropicOAuthAccountForPartialUsageTest(), parsed)
				require.Error(t, err)
				require.Nil(t, result, "HTTP错误不能形成成功用量结果")
				var failover *UpstreamFailoverError
				if tc.wantFailover {
					require.ErrorAs(t, err, &failover)
					require.Equal(t, 400, failover.StatusCode)
					require.False(t, failover.RetryableOnSameAccount)
					require.JSONEq(t, tc.body, string(failover.ResponseBody))
				} else {
					require.NotErrorAs(t, err, &failover)
					require.Equal(t, 400, recorder.Code)
				}
				require.Equal(t, 1, upstream.calls, "分类不增加同账号提交或额外重试预算")
				require.NotNil(t, upstream.lastReq)
			})
		}
	}
}
