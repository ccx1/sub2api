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

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestGeminiUpstreamCompatibleSafetySettings(t *testing.T) {
	for _, protocol := range []string{APIProtocolChatCompletions, APIProtocolResponses, APIProtocolAnthropic} {
		for _, stream := range []bool{false, true} {
			for _, key := range []string{"safetySettings", "safety_settings"} {
				t.Run(fmt.Sprintf("%s/%s/stream=%t", protocol, key, stream), func(t *testing.T) {
					body := `{"contents":[{"parts":[{"text":"hello"}]}],"` + key + `":[{"category":"HARM_CATEGORY_HARASSMENT","threshold":"BLOCK_MEDIUM_AND_ABOVE"}]}`
					upstream, result, rec := forwardGeminiSafetyFixture(t, geminiSafetyFixture{protocol, stream, body})
					require.Len(t, upstream.requests, 1)
					require.False(t, gjson.GetBytes(upstream.lastBody, key).Exists())
					require.Equal(t, "gemini-upstream", gjson.GetBytes(upstream.lastBody, "model").String())
					require.Equal(t, 16, result.Usage.InputTokens)
					require.Equal(t, 4, result.Usage.CacheReadInputTokens)
					require.Equal(t, 2, result.Usage.OutputTokens)
					require.Equal(t, http.StatusOK, rec.Code)
					require.Contains(t, rec.Body.String(), "OK")
					require.NotContains(t, rec.Body.String(), "error")
				})
			}
		}
	}
}

func TestGeminiUpstreamNativePreservesSafetySettings(t *testing.T) {
	body := `{"contents":[{"parts":[{"text":"hello"}]}],"safetySettings":[{"category":"x"}],"safety_settings":[{"category":"y"}]}`
	upstream, _, rec := forwardGeminiSafetyFixture(t, geminiSafetyFixture{APIProtocolGemini, false, body})
	require.Len(t, upstream.requests, 1)
	for _, key := range []string{"safetySettings", "safety_settings"} {
		require.Equal(t, gjson.Get(body, key).Raw, gjson.GetBytes(upstream.lastBody, key).Raw)
	}
	require.Equal(t, http.StatusOK, rec.Code)
}

func TestGeminiUpstreamCompatibleSafetySettingsCountTokens(t *testing.T) {
	upstream := &httpUpstreamRecorder{}
	svc := NewGeminiMessagesCompatService(nil, nil, nil, nil, nil, nil, upstream, nil, rawChatCompletionsTestConfig())
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-public:countTokens", nil)
	body := []byte(`{"contents":[{"parts":[{"text":"hello"}]}],"safetySettings":[{"category":"x"}],"safety_settings":null}`)
	result, err := svc.ForwardNative(context.Background(), c, geminiBridgeAccount(APIProtocolChatCompletions), "gemini-public", "countTokens", false, body)
	require.NoError(t, err)
	require.True(t, result.UsageUnavailable)
	require.Empty(t, upstream.requests)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Positive(t, gjson.Get(rec.Body.String(), "totalTokens").Int())
}

type geminiSafetyFixture struct {
	protocol string
	stream   bool
	body     string
}

func forwardGeminiSafetyFixture(t *testing.T, fixture geminiSafetyFixture) (*geminiBridgeUpstream, *ForwardResult, *httptest.ResponseRecorder) {
	t.Helper()
	upstream := &geminiBridgeUpstream{}
	cfg := rawChatCompletionsTestConfig()
	svc := NewGeminiMessagesCompatService(nil, nil, nil, nil, nil, nil, upstream, nil, cfg)
	svc.upstreamBridge = &OpenAIGatewayService{cfg: cfg, httpUpstream: upstream}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-public:generateContent", strings.NewReader(fixture.body))
	result, err := svc.ForwardNative(context.Background(), c, geminiBridgeAccount(fixture.protocol), "gemini-public", "generateContent", fixture.stream, []byte(fixture.body))
	require.NoError(t, err, rec.Body.String())
	require.NotNil(t, result)
	if fixture.protocol != APIProtocolGemini {
		restored, err := io.ReadAll(c.Request.Body)
		require.NoError(t, err)
		require.JSONEq(t, fixture.body, string(restored))
	}
	return upstream, result, rec
}
