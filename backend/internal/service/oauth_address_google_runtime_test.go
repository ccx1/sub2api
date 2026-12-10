package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type googleOAuthAddressRepo struct {
	SettingRepository
	values  map[string]string
	readErr error
}

func (r *googleOAuthAddressRepo) GetValue(_ context.Context, key string) (string, error) {
	if r.readErr != nil {
		return "", r.readErr
	}
	if value, ok := r.values[key]; ok {
		return value, nil
	}
	return "", ErrSettingNotFound
}

func googleOAuthAddressSettings(t *testing.T, key, target string) *SettingService {
	t.Helper()
	raw, err := json.Marshal(storedOAuthAddress{URL: target})
	require.NoError(t, err)
	cfg := &config.Config{}
	cfg.Security.URLAllowlist.AllowInsecureHTTP = true
	return NewSettingService(&googleOAuthAddressRepo{values: map[string]string{
		SettingKeyOAuthAddressPrefix + key: string(raw),
	}}, cfg)
}

type googleOAuthLoopbackUpstream struct {
	HTTPUpstream
	client *http.Client
	host   string
	calls  int
}

func (u *googleOAuthLoopbackUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.calls++
	if req.URL.Host != u.host {
		return nil, errors.New("unexpected upstream host; external forwarding blocked")
	}
	return u.client.Do(req)
}

func TestGeminiOAuthAddressForwardNative(t *testing.T) {
	for _, tc := range []struct {
		name, key, action string
		project, stream   bool
		compat            bool
	}{
		{"studio generate", "gemini.ai_studio.generate", "generateContent", false, false, false},
		{"studio stream", "gemini.ai_studio.stream", "streamGenerateContent", false, true, false},
		{"studio count", "gemini.ai_studio.count_tokens", "countTokens", false, false, false},
		{"code assist stream", "gemini.code_assist.stream", "streamGenerateContent", true, true, false},
		{"code assist nonstream conversion", "gemini.code_assist.stream", "generateContent", true, false, false},
		{"studio compat", "gemini.ai_studio.generate", "generateContent", false, false, true},
		{"code assist compat", "gemini.code_assist.stream", "generateContent", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seen := make(chan *http.Request, 1)
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen <- r.Clone(context.Background())
				require.Equal(t, "Bearer synthetic-google-token", r.Header.Get("Authorization"))
				if tc.stream || tc.project {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, "data: {\"response\":{\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"ok\"}]},\"finishReason\":\"STOP\"}]}}\n\n")
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"ok"}]}}],"totalTokens":3}`)
			}))
			defer server.Close()
			template := server.URL + "/relay/{model}:action?route=oauth"
			if tc.project {
				template = server.URL + "/full/code-assist?route=oauth"
			}
			settings := googleOAuthAddressSettings(t, tc.key, template)
			host := strings.TrimPrefix(server.URL, "https://")
			settings.cfg.Security.URLAllowlist.Enabled = true
			settings.cfg.Security.URLAllowlist.UpstreamHosts = []string{host}
			settings.cfg.Security.URLAllowlist.AllowPrivateHosts = true
			upstream := &googleOAuthLoopbackUpstream{client: server.Client(), host: host}
			svc := &GeminiMessagesCompatService{cfg: settings.cfg, tokenProvider: &GeminiTokenProvider{}, httpUpstream: upstream}
			svc.SetOAuthAddressSettings(settings)
			account := &Account{ID: 81, Platform: PlatformGemini, Type: AccountTypeOAuth, Credentials: map[string]any{
				"access_token": "synthetic-google-token", "expires_at": time.Now().Add(time.Hour).Format(time.RFC3339),
			}}
			if tc.project {
				account.Credentials["project_id"] = "synthetic-project"
			}
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/test", nil)
			var result *ForwardResult
			var err error
			if tc.compat {
				result, err = svc.Forward(context.Background(), c, account,
					[]byte(`{"model":"gemini-fixture","max_tokens":16,"messages":[{"role":"user","content":"hello"}]}`))
			} else {
				result, err = svc.ForwardNative(context.Background(), c, account, "gemini-fixture", tc.action, tc.stream,
					[]byte(`{"contents":[{"role":"user","parts":[{"text":"hello"}]}]}`))
			}
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Equal(t, http.StatusOK, recorder.Code)
			require.Equal(t, 1, upstream.calls)
			request := <-seen
			wantPath := "/relay/gemini-fixture:action"
			if tc.project {
				wantPath = "/full/code-assist"
			}
			require.Equal(t, wantPath, request.URL.Path)
			require.Equal(t, "oauth", request.URL.Query().Get("route"))
			require.Equal(t, upstream.host, request.Host)
		})
	}
}

func TestGeminiOAuthAddressDoesNotOverrideExplicitOrOtherCredentials(t *testing.T) {
	settings := googleOAuthAddressSettings(t, "gemini.ai_studio.generate", "https://relay.example/models/{model}:generate")
	for _, account := range []*Account{
		{Type: AccountTypeOAuth, Credentials: map[string]any{"base_url": "https://account.example"}},
		{Type: AccountTypeAPIKey}, {Type: AccountTypeServiceAccount},
	} {
		got, err := resolveGeminiOAuthAddress(context.Background(), settings, geminiOAuthAddressInput{
			account: account, fallback: "https://existing.example/model", model: "gemini-fixture", action: "generateContent",
		})
		require.NoError(t, err)
		require.Equal(t, "https://existing.example/model", got)
	}
}

func TestGeminiOAuthAddressInvalidConfigurationFailsBeforeUpstream(t *testing.T) {
	for _, stored := range []string{`invalid-json`, `{"url":"https://relay.example/models/no-placeholder:generate"}`} {
		settings := NewSettingService(&googleOAuthAddressRepo{values: map[string]string{
			SettingKeyOAuthAddressPrefix + "gemini.ai_studio.generate": stored,
		}}, &config.Config{})
		upstream := &googleOAuthLoopbackUpstream{}
		svc := &GeminiMessagesCompatService{cfg: settings.cfg, settingService: settings, tokenProvider: &GeminiTokenProvider{}, httpUpstream: upstream}
		account := &Account{Platform: PlatformGemini, Type: AccountTypeOAuth, Credentials: map[string]any{"access_token": "synthetic"}}
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/test", nil)
		_, err := svc.ForwardNative(context.Background(), c, account, "gemini-fixture", "generateContent", false,
			[]byte(`{"contents":[{"parts":[{"text":"hello"}]}]}`))
		require.Error(t, err)
		require.Zero(t, upstream.calls)
	}
}

func TestGeminiOAuthAddressRejectsModelPathInjection(t *testing.T) {
	settings := googleOAuthAddressSettings(t, "gemini.ai_studio.generate", "https://relay.example/models/{model}:generate")
	for _, model := range []string{"../other", "gemini?key=stolen", "gemini#fragment", "gemini%2fadmin"} {
		_, err := resolveGeminiOAuthAddress(context.Background(), settings, geminiOAuthAddressInput{
			account: &Account{Type: AccountTypeOAuth}, fallback: "https://existing.example/model", model: model, action: "generateContent",
		})
		require.Error(t, err)
	}
}

func TestAntigravityOAuthAddressRetryLoop(t *testing.T) {
	for _, action := range []string{"generateContent", "streamGenerateContent"} {
		t.Run(action, func(t *testing.T) {
			seen := make(chan *http.Request, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen <- r.Clone(context.Background())
				body, _ := io.ReadAll(r.Body)
				require.JSONEq(t, `{"model":"synthetic-model"}`, string(body))
				require.Equal(t, "Bearer synthetic-ag-token", r.Header.Get("Authorization"))
				_, _ = io.WriteString(w, `{"ok":true}`)
			}))
			defer server.Close()
			key := "antigravity.generate"
			if action == "streamGenerateContent" {
				key = "antigravity.stream"
			}
			settings := googleOAuthAddressSettings(t, key, server.URL+"/complete/inference?custom=true")
			upstream := &googleOAuthLoopbackUpstream{client: server.Client(), host: strings.TrimPrefix(server.URL, "http://")}
			p := antigravityRetryLoopParams{
				ctx: context.Background(), account: &Account{ID: 91, Type: AccountTypeOAuth, Platform: PlatformAntigravity},
				action: action, accessToken: "synthetic-ag-token", body: []byte(`{"model":"synthetic-model"}`),
				settingService: settings, httpUpstream: upstream,
			}
			result, err := (&AntigravityGatewayService{}).antigravityRetryLoop(p)
			require.NoError(t, err)
			require.NotNil(t, result.resp)
			require.NoError(t, result.resp.Body.Close())
			request := <-seen
			require.Equal(t, "/complete/inference", request.URL.Path)
			require.Equal(t, "true", request.URL.Query().Get("custom"))
			require.Equal(t, upstream.host, request.Host)
			require.Equal(t, 1, upstream.calls)
		})
	}
}

func TestAntigravityOAuthAddressFailureAndDailyFallback(t *testing.T) {
	p := antigravityRetryLoopParams{ctx: context.Background(), account: &Account{Type: AccountTypeOAuth}, action: "streamGenerateContent"}
	fallback := "https://daily-cloudcode-pa.googleapis.com"
	req, err := newAntigravityOAuthRequest(p, fallback, []byte(`{}`))
	require.NoError(t, err)
	require.Equal(t, fallback+"/v1internal:streamGenerateContent?alt=sse", req.URL.String())
	p.settingService = NewSettingService(&googleOAuthAddressRepo{readErr: errors.New("settings unavailable")}, &config.Config{})
	request, err := newAntigravityOAuthRequest(p, fallback, []byte(`{}`))
	require.Error(t, err)
	require.Nil(t, request)
}
