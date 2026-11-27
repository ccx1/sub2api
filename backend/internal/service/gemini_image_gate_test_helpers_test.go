//go:build unit

package service

import (
	"io"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

// 使用本地已支持的 Gemini API Key 路径，避免依赖暂缓的 Vertex API Key 认证。
func newGeminiImageGateTestService() (*GeminiMessagesCompatService, *geminiCompatHTTPUpstreamStub) {
	upstream := &geminiCompatHTTPUpstreamStub{response: &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`{"candidates":[{"content":{"parts":[{"text":"fixture"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":5}}`)),
	}}
	return &GeminiMessagesCompatService{
		tokenProvider: &GeminiTokenProvider{},
		httpUpstream:  upstream,
		cfg:           &config.Config{},
	}, upstream
}

func geminiImageGateTestAccount(baseURL string) *Account {
	if baseURL == "" {
		baseURL = "https://generativelanguage.googleapis.com"
	}
	return &Account{
		ID: 1, Platform: PlatformGemini, Type: AccountTypeAPIKey, Concurrency: 1,
		Credentials: map[string]any{"api_key": "fixture-only", "base_url": baseURL},
	}
}
