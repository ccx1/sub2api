//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type geminiLoopbackTransport struct {
	client *http.Client
	host   string
}

func (u geminiLoopbackTransport) Do(r *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	if r.URL.Host != u.host {
		return nil, errors.New("unexpected fixture host")
	}
	return u.client.Do(r)
}
func (u geminiLoopbackTransport) DoWithTLS(r *http.Request, proxy string, id int64, n int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(r, proxy, id, n)
}

func TestGeminiUpstreamLoopback(t *testing.T) {
	for _, scenario := range []string{"success", "rejected", "timeout"} {
		t.Run(scenario, func(t *testing.T) {
			requests := make(chan [4]string, 2)
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				requests <- [4]string{r.URL.Path, r.Header.Get("Authorization"), gjson.GetBytes(body, "model").String(), string(body)}
				switch scenario {
				case "success":
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, `{"id":"fixture","model":"gemini-upstream","choices":[{"index":0,"message":{"role":"assistant","content":"hello fixture"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":2,"total_tokens":12,"prompt_tokens_details":{"cached_tokens":3}}}`)
				case "rejected":
					w.WriteHeader(http.StatusBadRequest)
					_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"fixture refusal"}}`)
				case "timeout":
					<-r.Context().Done()
				}
			}))
			defer up.Close()
			fixtureURL, err := url.Parse(up.URL)
			require.NoError(t, err)
			client := up.Client()
			client.Timeout = 3 * time.Second
			if scenario == "timeout" {
				client.Timeout = 200 * time.Millisecond
			}
			cfg := rawChatCompletionsTestConfig()
			cfg.Security.URLAllowlist.AllowPrivateHosts = true
			transport := geminiLoopbackTransport{client, fixtureURL.Host}
			svc := NewGeminiMessagesCompatService(nil, nil, nil, nil, nil, nil, transport, nil, cfg)
			svc.upstreamBridge = &OpenAIGatewayService{cfg: cfg, httpUpstream: transport}
			account := geminiBridgeAccount(APIProtocolAdaptive)
			account.Credentials["api_base_urls"] = map[string]any{APIProtocolChatCompletions: up.URL + "/tenant"}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-public:generateContent", nil)
			body := []byte(`{"contents":[{"role":"user","parts":[{"text":"test"}]}],"safetySettings":[{"category":"x"}],"safety_settings":[{"category":"y"}]}`)
			result, err := svc.ForwardNative(context.Background(), c, account, "gemini-public", "generateContent", false, body)
			require.Len(t, requests, 1)
			observed := <-requests
			require.Equal(t, []string{"/tenant/v1/chat/completions", "Bearer fixture-key", "gemini-upstream"}, observed[:3])
			require.False(t, gjson.Get(observed[3], "safetySettings").Exists())
			require.False(t, gjson.Get(observed[3], "safety_settings").Exists())
			if scenario != "success" {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, 7, result.Usage.InputTokens)
			require.Equal(t, 3, result.Usage.CacheReadInputTokens)
			require.Equal(t, 2, result.Usage.OutputTokens)
			require.True(t, strings.Contains(rec.Body.String(), "hello fixture"))
			require.True(t, gjson.Get(rec.Body.String(), "candidates.0.content.parts").IsArray())
		})
	}
}
