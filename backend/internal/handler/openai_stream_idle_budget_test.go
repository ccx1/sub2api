//go:build unit

package handler

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const idleBudgetCreated = `data: {"type":"response.created","response":{"id":"resp_idle_budget","object":"response","model":"gpt-5.4","status":"in_progress","output":[]}}` + "\n\n"

type idleBudgetUpstream struct {
	service.HTTPUpstream
	client *http.Client
	target *url.URL
	mu     sync.Mutex
	ids    []int64
	paths  []string
}

func (u *idleBudgetUpstream) Do(req *http.Request, _ string, id int64, _ int) (*http.Response, error) {
	u.mu.Lock()
	u.ids = append(u.ids, id)
	u.paths = append(u.paths, req.URL.Path)
	u.mu.Unlock()
	// 只把真实受测调用指向本任务 loopback，未知目标不能透传外部。
	if req.URL.Host != "idle-budget.invalid" {
		return nil, fmt.Errorf("unexpected test upstream: %s", req.URL.Host)
	}
	forward := req.Clone(req.Context())
	location := *req.URL
	location.Scheme, location.Host = u.target.Scheme, u.target.Host
	forward.URL, forward.Host = &location, u.target.Host
	return u.client.Do(forward)
}

func (u *idleBudgetUpstream) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxy, id, concurrency)
}

func (u *idleBudgetUpstream) requests() ([]int64, []string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]int64(nil), u.ids...), append([]string(nil), u.paths...)
}

type idleBudgetCounter struct {
	service.TimeoutCounterCache
	mu     sync.Mutex
	counts map[int64]int
}

func (c *idleBudgetCounter) IncrementTimeoutCount(_ context.Context, id int64, _ int) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.counts[id]++
	return int64(c.counts[id]), nil
}

func (c *idleBudgetCounter) recorded() map[int64]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	copy := make(map[int64]int, len(c.counts))
	for id, count := range c.counts {
		copy[id] = count
	}
	return copy
}

type idleBudgetFixture struct {
	cfg      *config.Config
	handler  *OpenAIGatewayHandler
	upstream *idleBudgetUpstream
	usage    *openAIWSUsageHandlerUsageLogRepoStub
	counter  *idleBudgetCounter
	repo     *preContentAccountRepo
	settings *service.SettingService
	started  chan struct{}
}

func newIdleBudgetFixture(t *testing.T, prefix string, configuredRetry bool) *idleBudgetFixture {
	t.Helper()
	fixture := &idleBudgetFixture{started: make(chan struct{}, 8)}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_, _ = io.Copy(io.Discard, req.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-Id", "idle-budget-"+req.Header.Get("Authorization"))
		_, _ = io.WriteString(w, prefix)
		w.(http.Flusher).Flush()
		fixture.started <- struct{}{}
		select {
		case <-req.Context().Done():
		case <-time.After(8 * time.Second):
		}
	}))
	t.Cleanup(provider.Close)
	target, err := url.Parse(provider.URL)
	require.NoError(t, err)
	fixture.upstream = &idleBudgetUpstream{client: provider.Client(), target: target}
	accounts := preContentAccounts(3)
	for i := range accounts {
		accounts[i].Credentials["base_url"] = "http://idle-budget.invalid/v1"
		accounts[i].Credentials["api_key"] = fmt.Sprintf("fixture-key-%d", i)
		accounts[i].Extra = map[string]any{"openai_passthrough": false}
	}
	fixture.repo = &preContentAccountRepo{grokCredentialHandlerRepo: &grokCredentialHandlerRepo{accounts: accounts}}
	fixture.usage = &openAIWSUsageHandlerUsageLogRepoStub{created: make(chan *service.UsageLog, 8)}
	fixture.counter = &idleBudgetCounter{counts: make(map[int64]int)}
	cfg := &config.Config{RunMode: config.RunModeSimple}
	fixture.cfg = cfg
	cfg.Gateway.MaxAccountSwitches = 10
	cfg.Gateway.StreamDataIntervalTimeout = 1
	cfg.Gateway.StreamKeepaliveInterval = 1
	cfg.Security.URLAllowlist.AllowInsecureHTTP = true
	values := map[string]string{
		service.SettingKeyStreamTimeoutSettings: `{"enabled":true,"action":"temp_unsched","temp_unsched_minutes":1,"threshold_count":10,"threshold_window_minutes":10}`,
		service.SettingKeyUpstreamErrorRetry:    fmt.Sprintf(`{"enabled":%t,"max_retries":5,"delay_ms":100,"errors":"502\n504\nidle timeout"}`, configuredRetry),
	}
	fixture.settings = service.NewSettingService(&contentModerationHandlerSettingRepo{values: values}, cfg)
	limits := service.NewRateLimitService(fixture.repo, nil, cfg, nil, nil)
	limits.SetSettingService(fixture.settings)
	limits.SetTimeoutCounterCache(fixture.counter)
	billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	gateway := service.NewOpenAIGatewayService(fixture.repo, nil, fixture.usage, nil, nil, nil, nil, nil,
		cfg, nil, nil, service.NewBillingService(cfg, nil), limits, billing, fixture.upstream,
		&service.DeferredService{}, nil, nil, nil, nil, nil, fixture.settings, nil)
	t.Cleanup(gateway.CloseOpenAIWSPool)
	concurrency := service.NewConcurrencyService(&concurrencyCacheMock{
		acquireUserSlotFn:    func(context.Context, int64, int, string) (bool, error) { return true, nil },
		acquireAccountSlotFn: func(context.Context, int64, int, string) (bool, error) { return true, nil },
	})
	fixture.handler = NewOpenAIGatewayHandler(gateway, concurrency, billing, &service.APIKeyService{}, nil, nil, nil, nil, cfg)
	return fixture
}

func (f *idleBudgetFixture) serve(ctx context.Context) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	body := `{"model":"gpt-5.4","input":"hello","stream":true}`
	ctx = service.WithUpstreamErrorRetry(ctx, f.settings)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewBufferString(body)).WithContext(ctx)
	c.Request.Header.Set("Content-Type", "application/json")
	groupID := int64(9410)
	key := &service.APIKey{ID: 9411, UserID: 9412, GroupID: &groupID, AllowLongContext: true,
		Group: &service.Group{ID: groupID, Platform: service.PlatformOpenAI, Status: service.StatusActive, Hydrated: true, RateMultiplier: 1},
		User:  &service.User{ID: 9412, Status: service.StatusActive, Balance: 100}}
	c.Set(string(middleware.ContextKeyAPIKey), key)
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: key.UserID, Concurrency: 1})
	f.handler.Responses(c)
	return rec
}

func TestOpenAIStreamIdleHandlerStopsAfterOneAccountSwitch(t *testing.T) {
	for _, configuredRetry := range []bool{false, true} {
		t.Run(fmt.Sprintf("configured_retry=%t", configuredRetry), func(t *testing.T) {
			fixture := newIdleBudgetFixture(t, idleBudgetCreated, configuredRetry)
			fixture.cfg.Gateway.StreamDataIntervalTimeout = 2
			rec := fixture.serve(context.Background())
			ids, paths := fixture.upstream.requests()
			require.Len(t, ids, 2, rec.Body.String())
			require.NotEqual(t, ids[0], ids[1], "same-account configured retry must not consume another idle attempt")
			require.Equal(t, []string{"/v1/responses", "/v1/responses"}, paths)
			require.Equal(t, map[int64]int{ids[0]: 1, ids[1]: 1}, fixture.counter.recorded())
			require.Empty(t, fixture.repo.setTempIDs, "threshold 10 must not be bypassed by generic 502 penalties")
			require.Empty(t, fixture.repo.setErrorIDs)
			require.Empty(t, fixture.repo.rateLimitIDs)
			require.Equal(t, "text/event-stream", rec.Header().Get("Content-Type"))
			require.Contains(t, rec.Body.String(), "Upstream service temporarily unavailable")
			require.Equal(t, 1, strings.Count(rec.Body.String(), "event: response.failed"), "a committed heartbeat stream needs exactly one readable terminal failure")
			require.NotContains(t, rec.Body.String(), "response.completed")
		})
	}
}

func TestOpenAIStreamIdleHandlerPreservesUsageAndNeverReplays(t *testing.T) {
	for _, visible := range []bool{false, true} {
		t.Run(fmt.Sprintf("visible=%t", visible), func(t *testing.T) {
			prefix := `data: {"type":"response.created","response":{"id":"resp_billable_idle","object":"response","model":"gpt-5.4","status":"in_progress","usage":{"input_tokens":17,"output_tokens":3,"total_tokens":20},"output":[]}}` + "\n\n"
			if visible {
				prefix += `data: {"type":"response.output_text.delta","delta":"visible answer"}` + "\n\n"
			}
			fixture := newIdleBudgetFixture(t, prefix, true)
			rec := fixture.serve(context.Background())
			ids, _ := fixture.upstream.requests()
			require.Len(t, ids, 1, rec.Body.String())
			require.Contains(t, rec.Body.String(), "stream_timeout")
			if visible {
				require.Contains(t, rec.Body.String(), "visible answer")
			}
			require.Len(t, fixture.usage.created, 1, "observed upstream usage must reach the synchronous recording path")
			usage := <-fixture.usage.created
			require.Equal(t, ids[0], usage.AccountID)
			require.Equal(t, 17, usage.InputTokens)
			require.Equal(t, 3, usage.OutputTokens)
			require.Equal(t, map[int64]int{ids[0]: 1}, fixture.counter.recorded())
		})
	}
}

func TestOpenAIStreamIdleHandlerCanceledClientNeverSwitches(t *testing.T) {
	fixture := newIdleBudgetFixture(t, idleBudgetCreated, true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- fixture.serve(ctx) }()
	select {
	case <-fixture.started:
	case <-time.After(3 * time.Second):
		t.Fatal("handler did not send to the real loopback upstream")
	}
	cancel()
	select {
	case rec := <-done:
		ids, _ := fixture.upstream.requests()
		require.Len(t, ids, 1, rec.Body.String())
		require.Empty(t, fixture.counter.recorded(), "client cancellation must not punish the account as idle")
		require.NotContains(t, rec.Body.String(), "response.completed")
	case <-time.After(3 * time.Second):
		t.Fatal("canceled handler did not release the upstream")
	}
}
