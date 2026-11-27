package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type managementLoopbackHTTP struct{ client *http.Client }

func (u managementLoopbackHTTP) Do(r *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	return u.client.Do(r)
}
func (u managementLoopbackHTTP) DoWithTLS(r *http.Request, _ string, _ int64, _ int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.client.Do(r)
}

func TestDomesticProbeRealCallerAcrossProtocols(t *testing.T) {
	for _, protocol := range []string{APIProtocolChatCompletions, APIProtocolResponses, APIProtocolAnthropic} {
		t.Run(protocol, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				var payload map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
				require.Equal(t, true, payload["stream"])
				w.Header().Set("Content-Type", "text/event-stream")
				switch protocol {
				case APIProtocolResponses:
					require.Equal(t, "/v1/responses", r.URL.Path)
					_, _ = w.Write([]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"OK\"}\n\n"))
				case APIProtocolAnthropic:
					require.Contains(t, payload, "messages")
					_, _ = w.Write([]byte("data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"OK\"}}\n\n"))
				default:
					require.Equal(t, "/v1/chat/completions", r.URL.Path)
					_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"OK\"}}]}\n\n"))
				}
			}))
			defer server.Close()
			cfg := upstreamModelSyncTestConfig()
			cfg.Security.URLAllowlist.AllowInsecureHTTP = true
			svc := &AccountTestService{cfg: cfg, httpUpstream: managementLoopbackHTTP{server.Client()}}
			account := &Account{ID: 1, Platform: PlatformDeepseek, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "synthetic", "base_url": server.URL + "/v1", "api_protocol": protocol}}
			elapsed, measured := svc.probeDomesticRoute(context.Background(), account, "deepseek-flash")
			require.True(t, measured)
			require.True(t, domesticRouteFast(elapsed))
			require.Equal(t, 1, requests)
		})
	}
}

func TestWhitelistRealCallerAuthenticatesAndAppliesOnce(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		require.Equal(t, "/v1/models", r.URL.Path)
		require.Equal(t, "Bearer synthetic", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"live-model"}]}`))
	}))
	defer server.Close()
	cfg := upstreamModelSyncTestConfig()
	cfg.Security.URLAllowlist.AllowInsecureHTTP = true
	repo := &whitelistRepo{}
	svc := &AccountTestService{cfg: cfg, httpUpstream: managementLoopbackHTTP{server.Client()}, accountRepo: repo}
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "synthetic", "base_url": server.URL + "/v1"}}
	catalog, err := svc.SyncUpstreamModelWhitelist(context.Background(), account)
	require.NoError(t, err)
	require.Equal(t, []string{"live-model"}, catalog.Models)
	require.Equal(t, 1, requests)
	require.Equal(t, 1, repo.calls)
}

type vertexEditedLoopback struct {
	client   *http.Client
	target   *url.URL
	original string
}

func (u *vertexEditedLoopback) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.original = req.URL.String()
	cloned := req.Clone(req.Context())
	target := *req.URL
	target.Scheme = u.target.Scheme
	target.Host = u.target.Host
	cloned.URL = &target
	return u.client.Do(cloned)
}
func (u *vertexEditedLoopback) DoWithTLS(req *http.Request, p string, id int64, c int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, p, id, c)
}

func TestVertexPartialEditThenRealForwardRetainsAPIKeyAuthentication(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		require.Equal(t, "synthetic-key", r.Header.Get("x-goog-api-key"))
		require.Empty(t, r.Header.Get("Authorization"))
		require.Contains(t, r.URL.Path, "/publishers/google/models/gemini-3-flash-preview:generateContent")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(geminiVertexAPIKeyTestResponse))
	}))
	defer server.Close()
	repo := &updateAccountCredsRepoStub{account: &Account{ID: 811, Platform: PlatformGemini, Type: AccountTypeServiceAccount, Status: StatusActive, Credentials: map[string]any{"auth_mode": vertexAuthModeAPIKey, "api_key": "synthetic-key", "location": "global"}}}
	admin := &adminServiceImpl{accountRepo: repo}
	updated, err := admin.UpdateAccount(context.Background(), 811, &UpdateAccountInput{Credentials: map[string]any{"location": "us"}})
	require.NoError(t, err)
	target, err := url.Parse(server.URL)
	require.NoError(t, err)
	upstream := &vertexEditedLoopback{client: server.Client(), target: target}
	svc := &GeminiMessagesCompatService{cfg: upstreamModelSyncTestConfig(), httpUpstream: upstream}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/models/gemini-3-flash-preview:generateContent", nil)
	result, err := svc.ForwardNative(context.Background(), c, updated, "gemini-3-flash-preview", "generateContent", false, []byte(`{"contents":[{"role":"user","parts":[{"text":"hello"}]}]}`))
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, 1, requests)
	require.Contains(t, upstream.original, "https://aiplatform.googleapis.com/")
}
