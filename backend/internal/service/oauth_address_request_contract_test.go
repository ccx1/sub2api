package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func oauthAddressRequestContext(path string) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, path, nil)
	return c
}

func TestOAuthAddressConfiguredRequestsReachSavedCompleteURL(t *testing.T) {
	ctx := context.Background()
	seen := make(chan *http.Request, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Clone(ctx)
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer server.Close()
	cfg := &config.Config{}
	cfg.Security.URLAllowlist.AllowInsecureHTTP = true
	settings := NewSettingService(&oauthAddressTestRepo{}, cfg)
	anthropic := &GatewayService{cfg: cfg, settingService: settings}
	openai := &OpenAIGatewayService{cfg: cfg, settingService: settings}
	anthropicAccount := &Account{Platform: PlatformAnthropic, Type: AccountTypeOAuth}
	openaiAccount := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	body := []byte(`{"model":"fixture-model","input":"hello"}`)
	tests := []struct {
		key   string
		build func() (*http.Request, error)
	}{
		{"anthropic.messages", func() (*http.Request, error) {
			req, _, err := anthropic.buildUpstreamRequest(ctx, oauthAddressRequestContext("/v1/messages"), anthropicAccount,
				body, "synthetic-token", "oauth", "fixture-model", false, false)
			return req, err
		}},
		{"anthropic.count_tokens", func() (*http.Request, error) {
			req, _, err := anthropic.buildCountTokensRequest(ctx, oauthAddressRequestContext("/v1/messages/count_tokens"), anthropicAccount,
				body, "synthetic-token", "oauth", "fixture-model", false)
			return req, err
		}},
		{"openai.responses", func() (*http.Request, error) {
			return openai.buildUpstreamRequest(ctx, oauthAddressRequestContext("/v1/responses"), openaiAccount, body, "synthetic-token", false, "", false)
		}},
		{"openai.responses", func() (*http.Request, error) {
			return openai.buildUpstreamRequestOpenAIPassthrough(ctx, oauthAddressRequestContext("/v1/responses"), openaiAccount, body, "synthetic-token")
		}},
		{"grok.responses", func() (*http.Request, error) {
			target, err := buildGrokResponsesURL(&Account{Platform: PlatformGrok, Type: AccountTypeOAuth}, cfg, settings)
			if err != nil {
				return nil, err
			}
			return http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(`{}`))
		}},
		{"grok.chat_completions", func() (*http.Request, error) {
			target, err := buildGrokChatCompletionsURL(&Account{Platform: PlatformGrok, Type: AccountTypeOAuth}, cfg, settings)
			if err != nil {
				return nil, err
			}
			return http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(`{}`))
		}},
	}
	for _, tc := range tests {
		t.Run(tc.key, func(t *testing.T) {
			target := server.URL + "/full/" + tc.key + "?route=custom&keep=1"
			_, err := settings.UpdateOAuthAddress(ctx, tc.key, target)
			require.NoError(t, err)
			req, err := tc.build()
			require.NoError(t, err)
			require.Equal(t, target, req.URL.String())
			// 未匹配目的地址即停止，测试不会透传真实上游。
			require.Equal(t, strings.TrimPrefix(server.URL, "http://"), req.URL.Host)
			resp, err := server.Client().Do(req)
			require.NoError(t, err)
			require.NoError(t, resp.Body.Close())
			observed := <-seen
			require.Equal(t, req.URL.Host, observed.Host)
			require.Equal(t, "/full/"+tc.key, observed.URL.Path)
			require.Equal(t, "custom", observed.URL.Query().Get("route"))
			require.Equal(t, "1", observed.URL.Query().Get("keep"))
		})
	}
}

func TestOAuthAddressOpenAIWebSocketReachesSavedURL(t *testing.T) {
	ctx := context.Background()
	seen := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.URL.RequestURI()
		conn, err := websocket.Accept(w, r, nil)
		if err == nil {
			_ = conn.Close(websocket.StatusNormalClosure, "fixture complete")
		}
	}))
	defer server.Close()
	cfg := &config.Config{}
	cfg.Security.URLAllowlist.AllowInsecureHTTP = true
	settings := NewSettingService(&oauthAddressTestRepo{}, cfg)
	target := server.URL + "/relay/responses?route=ws"
	_, err := settings.UpdateOAuthAddress(ctx, "openai.responses", target)
	require.NoError(t, err)
	service := &OpenAIGatewayService{cfg: cfg, settingService: settings}
	wsURL, err := service.buildOpenAIResponsesWSURL(&Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth})
	require.NoError(t, err)
	require.Equal(t, "ws"+strings.TrimPrefix(target, "http"), wsURL)
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	require.NoError(t, err)
	_ = conn.Close(websocket.StatusNormalClosure, "fixture complete")
	require.Equal(t, "/relay/responses?route=ws", <-seen)
}

func TestOAuthAddressRequestFailureAndCredentialIsolation(t *testing.T) {
	ctx := context.Background()
	repo := &oauthAddressTestRepo{readErr: errors.New("fixture storage offline")}
	settings := NewSettingService(repo, &config.Config{})
	svc := &OpenAIGatewayService{cfg: &config.Config{}, settingService: settings}
	body := []byte(`{"model":"fixture-model","input":"hello"}`)
	req, err := svc.buildUpstreamRequest(ctx, oauthAddressRequestContext("/v1/responses"),
		&Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth}, body, "synthetic", false, "", false)
	require.Error(t, err)
	require.Nil(t, req)
	for _, account := range []*Account{
		{Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
		{Platform: PlatformGrok, Type: AccountTypeOAuth},
	} {
		resolved, err := resolveOpenAIOAuthAddress(ctx, settings, account, chatgptCodexURL)
		require.NoError(t, err)
		require.Equal(t, chatgptCodexURL, resolved)
	}
}

func TestOAuthAddressAntigravityModelFallbackKeepsOriginalDefault(t *testing.T) {
	account := &Account{Platform: PlatformAntigravity, Type: AccountTypeOAuth,
		Credentials: map[string]any{"plan_type": "pro"}}
	p := antigravityRetryLoopParams{ctx: context.Background(), account: account, action: "streamGenerateContent"}
	req, err := newAntigravityOAuthRequest(p, antigravity.BaseURL, []byte(`{}`))
	require.NoError(t, err)
	require.Equal(t, antigravity.BaseURL+"/v1internal:streamGenerateContent?alt=sse", req.URL.String())
}

func TestOAuthAddressGeminiAccountTestHonorsRelayOnlyAllowlist(t *testing.T) {
	for _, project := range []bool{false, true} {
		key := "gemini.ai_studio.stream"
		if project {
			key = "gemini.code_assist.stream"
		}
		cfg := &config.Config{}
		cfg.Security.URLAllowlist.Enabled = true
		cfg.Security.URLAllowlist.UpstreamHosts = []string{"relay.example"}
		settings := NewSettingService(&oauthAddressTestRepo{}, cfg)
		target := "https://relay.example/full/{model}:stream?route=custom"
		if project {
			target = "https://relay.example/full/stream?route=custom"
		}
		_, err := settings.UpdateOAuthAddress(context.Background(), key, target)
		require.NoError(t, err)
		account := &Account{Platform: PlatformGemini, Type: AccountTypeOAuth, Credentials: map[string]any{
			"access_token": "synthetic-token", "expires_at": time.Now().Add(time.Hour).Format(time.RFC3339),
		}}
		if project {
			account.Credentials["project_id"] = "synthetic-project"
		}
		tester := &AccountTestService{cfg: cfg, settingService: settings, geminiTokenProvider: &GeminiTokenProvider{}}
		req, err := tester.buildGeminiOAuthRequest(context.Background(), account, "gemini-fixture", []byte(`{"contents":[]}`))
		require.NoError(t, err)
		require.Equal(t, strings.Replace(target, "{model}", "gemini-fixture", 1), req.URL.String())
		require.Equal(t, "relay.example", req.Host)
	}
}

func TestOAuthAddressDerivedOpenAIPathsPreserveEncodingAndQuery(t *testing.T) {
	ctx := context.Background()
	settings := NewSettingService(&oauthAddressTestRepo{}, nil)
	_, err := settings.UpdateOAuthAddress(ctx, "openai.responses", "https://relay.example/tenant%2Fone/responses?route=1")
	require.NoError(t, err)
	account := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	for _, tc := range []struct{ fallback, want string }{
		{chatgptCodexURL + "/compact", "https://relay.example/tenant%2Fone/responses/compact?route=1"},
		{"https://chatgpt.com/backend-api/codex/images/generations", "https://relay.example/tenant%2Fone/images/generations?route=1"},
	} {
		got, err := resolveOpenAIOAuthAddress(ctx, settings, account, tc.fallback)
		require.NoError(t, err)
		require.Equal(t, tc.want, got)
	}
	svc := &OpenAIGatewayService{cfg: &config.Config{}, settingService: settings}
	req, err := svc.buildUpstreamRequest(ctx, oauthAddressRequestContext("/v1/responses/compact"), account,
		[]byte(`{"model":"fixture","input":"hello"}`), "synthetic", false, "", false)
	require.NoError(t, err)
	require.Equal(t, "/tenant%2Fone/responses/compact?route=1", req.URL.RequestURI())
}
