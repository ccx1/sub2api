//go:build unit

package service

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type payloadHTTPClient struct{ client *http.Client }

func (u *payloadHTTPClient) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	return u.client.Do(req)
}
func (u *payloadHTTPClient) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxy, id, concurrency)
}

func payloadGzip(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := gzip.NewWriter(&buf)
	_, err := writer.Write(data)
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	return buf.Bytes()
}

func TestAnthropicPayloadRealHTTPPreservesEntities(t *testing.T) {
	gin.SetMode(gin.TestMode)
	requestBody := []byte(" {\"model\":\"claude-sonnet-4\",\"stream\":true,\"messages\":[{\"role\":\"user\",\"content\":\"hi\"}]}\n")
	responseBody := []byte("event: message_start\r\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":3,\"output_tokens\":0}}}\r\n\r\nevent: message_delta\r\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":2}}\r\n\r\n")
	for _, compressed := range []bool{false, true} {
		t.Run(map[bool]string{false: "identity", true: "gzip"}[compressed], func(t *testing.T) {
			wireRequest, wireResponse := requestBody, responseBody
			if compressed {
				wireRequest, wireResponse = payloadGzip(t, requestBody), payloadGzip(t, responseBody)
			}
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				require.Equal(t, wireRequest, body)
				require.Equal(t, "/v1/messages", r.URL.Path)
				require.Equal(t, "upstream-key", r.Header.Get("X-Api-Key"))
				require.Empty(t, r.Header.Get("Cookie"))
				if compressed {
					require.Equal(t, "gzip", r.Header.Get("Content-Encoding"))
					w.Header().Set("Content-Encoding", "gzip")
				}
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("Set-Cookie", "secret=upstream")
				_, _ = w.Write(wireResponse)
			}))
			defer upstream.Close()
			cfg := &config.Config{Security: config.SecurityConfig{URLAllowlist: config.URLAllowlistConfig{AllowPrivateHosts: true, AllowInsecureHTTP: true}}}
			svc := &GatewayService{cfg: cfg, httpUpstream: &payloadHTTPClient{client: &http.Client{Transport: &http.Transport{DisableCompression: true}}}}
			account := &Account{ID: 701, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "upstream-key", "base_url": upstream.URL}, Extra: map[string]any{"anthropic_passthrough": true, "anthropic_payload_passthrough": true}}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewReader(wireRequest))
			c.Request.Header.Set("Cookie", "secret=client")
			if compressed {
				c.Request.Header.Set("Content-Encoding", "gzip")
			}
			decoded, original, err := pkghttputil.ReadJSONRequestBodyWithOriginal(c.Request, 1<<20)
			require.NoError(t, err)
			require.Equal(t, requestBody, original)
			cache := newMemInflightCache(1)
			billing := newInflightSvc(t, cache, 60)
			reservation, err := billing.ReserveInflight(c.Request.Context(), &User{ID: 1}, nil, nil, 0.9)
			require.NoError(t, err)
			c.Request = c.Request.WithContext(WithInflightReservation(c.Request.Context(), reservation))
			parsed := &ParsedRequest{Body: NewRequestBodyRef(decoded), Model: "claude-sonnet-4", Stream: true}
			result, err := svc.Forward(c.Request.Context(), c, account, parsed)
			require.NoError(t, err)
			require.Equal(t, wireResponse, rec.Body.Bytes())
			require.Empty(t, rec.Header().Get("Set-Cookie"))
			require.Empty(t, rec.Header().Get("Content-Length"))
			require.EqualValues(t, 1, calls.Load(), "raw POST must never replay")
			reservation.HandlerDone()
			if compressed {
				require.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))
				require.True(t, result.UsageUnavailable)
				require.True(t, result.UsageIncomplete)
				require.Equal(t, 1, cache.count(), "unknown compressed metering retains the automatic reservation")
				_, err = billing.ReserveInflight(context.Background(), &User{ID: 1}, nil, nil, 0.9)
				require.ErrorIs(t, err, ErrInsufficientBalance)
			} else {
				require.Equal(t, 3, result.Usage.InputTokens)
				require.Equal(t, 2, result.Usage.OutputTokens)
				require.False(t, result.UsageIncomplete)
				require.Zero(t, cache.count(), "known response without queued billing releases normally")
			}
		})
	}
}

func TestAnthropicPayloadPoliciesFailBeforeTransport(t *testing.T) {
	for _, tc := range []struct {
		name               string
		credentials, extra map[string]any
		body               string
	}{
		{name: "model_mapping", credentials: map[string]any{"model_mapping": map[string]any{"claude-sonnet-4": "other"}}},
		{name: "identity_strip", extra: map[string]any{"anthropic_strip_claude_code_identity": true}},
		{name: "cache_ttl", extra: map[string]any{"cache_ttl_override_enabled": true, "cache_ttl_override_target": "1h"}},
		{name: "deferred_tool_cache", body: `{"model":"claude-sonnet-4","tools":[{"name":"x","defer_loading":true,"cache_control":{"type":"ephemeral"}}],"messages":[]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := newAnthropicAPIKeyAccountForTest()
			account.Extra["anthropic_payload_passthrough"] = true
			for key, value := range tc.credentials {
				account.Credentials[key] = value
			}
			for key, value := range tc.extra {
				account.Extra[key] = value
			}
			body := tc.body
			if body == "" {
				body = `{"model":"claude-sonnet-4","messages":[]}`
			}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			_, err := (&GatewayService{}).Forward(context.Background(), c, account, &ParsedRequest{Body: NewRequestBodyRef([]byte(body)), Model: "claude-sonnet-4"})
			require.ErrorContains(t, err, "body rewrite policy")
			require.False(t, c.Writer.Written(), "reject before acquiring upstream or committing a body")
		})
	}
}

func TestAnthropicPayloadModeRequiresStrictExplicitOptIn(t *testing.T) {
	account := newAnthropicAPIKeyAccountForTest()
	require.False(t, account.IsAnthropicPayloadPassthroughEnabled(), "existing passthrough remains compatible by default")
	account.Extra["anthropic_payload_passthrough"] = "true"
	require.False(t, account.IsAnthropicPayloadPassthroughEnabled())
	account.Extra["anthropic_payload_passthrough"] = true
	require.True(t, account.IsAnthropicPayloadPassthroughEnabled())
	account.Extra["anthropic_passthrough"] = false
	require.False(t, account.IsAnthropicPayloadPassthroughEnabled())
}
