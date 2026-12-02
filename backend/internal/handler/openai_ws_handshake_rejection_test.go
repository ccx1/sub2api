//go:build unit

package handler

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	ws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type ranxiHandshakeRepo struct {
	openAIWSFailoverHandlerAccountRepoStub
	stateWrites []int64
}

func (r *ranxiHandshakeRepo) SetError(_ context.Context, id int64, _ string) error {
	r.stateWrites = append(r.stateWrites, id)
	return nil
}

func (r *ranxiHandshakeRepo) SetTempUnschedulable(_ context.Context, id int64, _ time.Time, _ string) error {
	r.stateWrites = append(r.stateWrites, id)
	return nil
}

func (r *ranxiHandshakeRepo) UpdateExtra(context.Context, int64, map[string]any) error { return nil }

type ranxiHandshakeTransport func(*http.Request) (*http.Response, error)

func (f ranxiHandshakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type ranxiHandshakeNoHTTP struct {
	service.HTTPUpstream
	calls atomic.Int32
}

func (u *ranxiHandshakeNoHTTP) Do(*http.Request, string, int64, int) (*http.Response, error) {
	u.calls.Add(1)
	return nil, errors.New("fixture rejects HTTP fallback")
}

type ranxiHandshakeCase struct {
	name, refusal, extra                             string
	status, switches                                 int
	prewarm, committed, quota, partial, wantB        bool
	silentQuota, handshakeState, bufferedQuota, noID bool
}

func TestRanxiWSHandlerSamePOST(t *testing.T) {
	runRanxiWSHandlerCases(t, []ranxiHandshakeCase{
		{name: "credential", status: 401, refusal: `{"error":{"code":"invalid_api_key"}}`, switches: 1, wantB: true},
		{name: "quota", status: 429, refusal: `{"error":{"type":"usage_limit_reached"}}`, switches: 1, wantB: true},
		{name: "function", status: 401, refusal: `{"error":{"code":"token_revoked"}}`, extra: `,"tools":[{"type":"function","name":"lookup","parameters":{"type":"object"}}]`, switches: 1, wantB: true},
		{name: "prewarm", status: 401, refusal: `{"error":{"code":"invalid_api_key"}}`, switches: 1, prewarm: true, wantB: true},
		{name: "budget_zero", status: 401, refusal: `{"error":{"code":"invalid_api_key"}}`},
		{name: "committed", status: 401, refusal: `{"error":{"code":"invalid_api_key"}}`, switches: 1, committed: true},
		{name: "relay", status: 401, refusal: `{"error":{"type":"authentication_error"}}`, switches: 1},
		{name: "bare", status: 401, refusal: "Unauthorized", switches: 1},
		{name: "proxy", status: 401, refusal: `{"error":{"code":"proxy_authentication_required"}}`, switches: 1},
		{name: "quota_conflict", status: 429, refusal: `{"error":{"code":"rate_limit_exceeded","type":"usage_limit_reached"}}`, switches: 1},
		{name: "bound_tools", status: 401, refusal: `{"error":{"code":"invalid_api_key"}}`, extra: `,"tools":[{"type":"file_search","vector_store_ids":["vs_A"]}]`, switches: 1},
		{name: "bound_conversation", status: 401, refusal: `{"error":{"code":"invalid_api_key"}}`, extra: `,"conversation":"conv_A"`, switches: 1},
		{name: "stream_quota", switches: 1, quota: true},
		{name: "stream_quota_partial", switches: 1, quota: true, partial: true},
	})
}

func runRanxiWSHandlerCases(t *testing.T, cases []ranxiHandshakeCase) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			var aHandshakes, bHandshakes, aFrames, bGenerations atomic.Int32
			bWire := make(chan []byte, 2)
			peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/backend-api/codex/responses" {
					w.WriteHeader(http.StatusNotImplemented)
					return
				}
				isA := r.Header.Get("Authorization") == "Bearer fixture-A"
				if isA {
					aHandshakes.Add(1)
				} else {
					bHandshakes.Add(1)
					if r.Header.Get("X-Codex-Turn-State") == "state-fixture-A" {
						t.Error("A's private handshake state cannot reach B")
					}
				}
				if isA && !tc.quota {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, tc.refusal)
					return
				}
				if isA && tc.handshakeState {
					w.Header().Set("X-Codex-Turn-State", "state-fixture-A")
				}
				conn, err := ws.Accept(w, r, &ws.AcceptOptions{InsecureSkipVerify: true})
				if err != nil {
					return
				}
				defer conn.CloseNow()
				for {
					_, raw, err := conn.Read(r.Context())
					if err != nil {
						return
					}
					if isA {
						aFrames.Add(1)
						if !tc.silentQuota {
							_ = conn.Write(r.Context(), ws.MessageText, []byte(`{"type":"response.created","sequence_number":12,"response":{"id":"resp_quota"}}`))
						}
						if tc.bufferedQuota {
							_ = conn.Write(r.Context(), ws.MessageText, []byte(`{"type":"codex.rate_limits","rate_limits":{"primary":{"used_percent":100}}}`))
						}
						failure := `{"type":"error","status_code":429,"error":{"type":"usage_limit_reached","message":"private upstream quota"}}`
						if tc.partial {
							failure = `{"type":"response.failed","response":{"id":"resp_quota","error":{"code":"usage_limit_reached","message":"private upstream quota"},"usage":{"input_tokens":7,"output_tokens":2}}}`
						}
						if tc.noID {
							failure = `{"type":"error","status_code":429,"error":{"type":"usage_limit_reached"},"usage":{"input_tokens":7,"output_tokens":2}}`
						}
						if tc.refusal != "" {
							failure = tc.refusal
						}
						_ = conn.Write(r.Context(), ws.MessageText, []byte(failure))
						return
					}
					if gjson.GetBytes(raw, "generate").Type != gjson.False {
						bGenerations.Add(1)
						bWire <- append([]byte(nil), raw...)
					}
					_ = conn.Write(r.Context(), ws.MessageText, []byte(`{"type":"response.completed","response":{"id":"resp_replacement","model":"gpt-5.1","status":"completed","output":[],"usage":{"input_tokens":7,"output_tokens":2}}}`))
				}
			}))
			t.Cleanup(peer.Close)
			target, err := url.Parse(peer.URL)
			require.NoError(t, err)
			transport := &http.Transport{Proxy: nil}
			t.Cleanup(transport.CloseIdleConnections)
			previous := http.DefaultClient
			http.DefaultClient = &http.Client{Transport: ranxiHandshakeTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "chatgpt.com" {
					return nil, errors.New("fixture refuses external traffic")
				}
				local := r.Clone(r.Context())
				local.URL.Scheme, local.URL.Host, local.Host = target.Scheme, target.Host, target.Host
				return transport.RoundTrip(local)
			})}
			t.Cleanup(func() { http.DefaultClient = previous })
			cfg := &config.Config{RunMode: config.RunModeSimple}
			cfg.Default.RateMultiplier = 1
			cfg.Gateway.OpenAIWS.Enabled, cfg.Gateway.OpenAIWS.OAuthEnabled = true, true
			cfg.Gateway.OpenAIWS.ResponsesWebsocketsV2, cfg.Gateway.OpenAIWS.ModeRouterV2Enabled = true, true
			cfg.Gateway.OpenAIWS.PrewarmGenerateEnabled = tc.prewarm
			cfg.Gateway.OpenAIWS.ReadTimeoutSeconds = 2
			groupID := int64(777)
			a := service.Account{ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Status: service.StatusActive, Schedulable: true, Concurrency: 1, GroupIDs: []int64{groupID}, Credentials: map[string]any{"access_token": "fixture-A"}, Extra: map[string]any{"openai_oauth_responses_websockets_v2_enabled": true, "openai_oauth_responses_websockets_v2_mode": service.OpenAIWSIngressModeCtxPool, "openai_oauth_ws_sse_acceleration": true}}
			b := a
			b.ID, b.Priority = 2, 1
			b.Credentials = map[string]any{"access_token": "fixture-B"}
			repo := &ranxiHandshakeRepo{openAIWSFailoverHandlerAccountRepoStub: openAIWSFailoverHandlerAccountRepoStub{accounts: []service.Account{a, b}}}
			usage := &openAIWSUsageHandlerUsageLogRepoStub{created: make(chan *service.UsageLog, 4)}
			up := &ranxiHandshakeNoHTTP{}
			gateway := service.NewOpenAIGatewayService(repo, nil, usage, nil, nil, nil, nil, nil, cfg, nil, nil, service.NewBillingService(cfg, nil), service.NewRateLimitService(repo, nil, cfg, nil, nil), nil, up, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
			t.Cleanup(gateway.CloseOpenAIWSPool)
			billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
			t.Cleanup(billing.Stop)
			h := NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(nil), billing, service.NewAPIKeyService(nil, nil, nil, nil, nil, nil, cfg), nil, nil, nil, nil, cfg)
			h.maxAccountSwitches = tc.switches
			key := &service.APIKey{ID: 7772, UserID: 7773, AllowLongContext: true, GroupID: &groupID, User: &service.User{ID: 7773, Status: service.StatusActive}, Group: &service.Group{ID: groupID, Platform: service.PlatformOpenAI, Status: service.StatusActive}}
			router := gin.New()
			router.Use(func(c *gin.Context) {
				c.Set(string(middleware.ContextKeyAPIKey), key)
				c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: key.UserID})
				if tc.committed {
					c.Writer.WriteHeaderNow()
				}
			})
			var posts atomic.Int32
			router.POST("/v1/responses", func(c *gin.Context) { posts.Add(1); h.Responses(c) })
			body := `{"model":"gpt-5.1","input":[{"role":"user","content":"synthetic text"}],"stream":true` + tc.extra + `}`
			request := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/responses", strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, request)
			require.EqualValues(t, 1, posts.Load())
			require.Zero(t, up.calls.Load(), "only the real WS dependency may run")
			if tc.quota {
				require.EqualValues(t, 1, aFrames.Load())
				if !tc.wantB && !tc.silentQuota {
					require.Equal(t, 1, strings.Count(rec.Body.String(), `"type":"response.failed"`))
				}
				require.NotContains(t, rec.Body.String(), `"type":"error"`)
				require.NotContains(t, rec.Body.String(), "private upstream")
			} else {
				require.Zero(t, aFrames.Load(), "A receives zero generation/prewarm frames")
			}
			if tc.wantB {
				require.EqualValues(t, 1, bHandshakes.Load(), "B must be reached within the original POST")
				require.EqualValues(t, 1, bGenerations.Load())
				require.Equal(t, 1, strings.Count(rec.Body.String(), `"type":"response.completed"`))
				outgoing := <-bWire
				require.NotContains(t, rec.Body.String(), `"type":"codex.rate_limits"`, "A's buffered control metadata is never delivered as B's response")
				require.JSONEq(t, gjson.Get(body, "input").Raw, gjson.GetBytes(outgoing, "input").Raw)
				if tc.extra != "" {
					require.JSONEq(t, gjson.Get(body, "tools").Raw, gjson.GetBytes(outgoing, "tools").Raw)
				}
				require.NotEqual(t, "state-fixture-A", rec.Header().Get("X-Codex-Turn-State"))
			} else {
				require.Zero(t, bHandshakes.Load(), "unsafe/budget-limited request cannot reach B")
			}
			if tc.wantB || tc.partial {
				wantAccounts := []int64{2}
				if tc.partial {
					wantAccounts = []int64{1}
					if tc.wantB {
						wantAccounts = append(wantAccounts, 2)
					}
				}
				seen := make(map[int64]bool)
				for range wantAccounts {
					select {
					case row := <-usage.created:
						require.Contains(t, wantAccounts, row.AccountID)
						require.False(t, seen[row.AccountID], "one usage row per actual account attempt")
						seen[row.AccountID] = true
						require.Equal(t, 7, row.InputTokens)
						require.Equal(t, 2, row.OutputTokens)
					case <-ctx.Done():
						t.Fatal("missing authoritative usage")
					}
				}
				require.Empty(t, usage.created, "one request records usage exactly once")
			}
		})
	}
}
