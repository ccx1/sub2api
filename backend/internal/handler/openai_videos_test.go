//go:build unit

package handler

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type videoHandlerHTTP struct {
	service.HTTPUpstream
	client *http.Client
}

func (u videoHandlerHTTP) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	client := *u.client
	if service.HTTPUpstreamRedirectsDisabled(req.Context()) {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	return client.Do(req)
}

type videoHandlerBindings struct {
	grokMediaSlotBindings
	storeErr error
}

func (b *videoHandlerBindings) SetGrokVideoPendingBilling(ctx context.Context, key string, payload []byte, ttl time.Duration) error {
	if b.storeErr != nil {
		return b.storeErr
	}
	return b.grokMediaSlotBindings.SetGrokVideoPendingBilling(ctx, key, payload, ttl)
}
func (b *videoHandlerBindings) ReleaseGrokVideoBilled(_ context.Context, key string) error {
	delete(b.billed, key)
	return nil
}

type videoLifecycleFixture struct {
	h             *OpenAIGatewayHandler
	engine        *gin.Engine
	accounts      []service.Account
	bindings      *videoHandlerBindings
	slots         *grokMediaSlotsCache
	billing       *imageSettlementHTTPRepo
	logs          *imageSettlementUsageRepo
	key           *service.APIKey
	actor         string
	createPath    string
	upstreamCalls atomic.Int32
}

func newVideoLifecycleFixture(t *testing.T) *videoLifecycleFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	f := &videoLifecycleFixture{bindings: &videoHandlerBindings{}, slots: &grokMediaSlotsCache{accounts: map[string]int64{}, users: map[string]int64{}}, billing: &imageSettlementHTTPRepo{}, logs: &imageSettlementUsageRepo{}}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.upstreamCalls.Add(1)
		require.Equal(t, "Bearer video-key", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && (r.URL.Path == "/v1/videos" || r.URL.Path == "/v1/videos/generations"):
			f.createPath = r.URL.Path
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.Equal(t, int64(30), gjson.GetBytes(body, "seconds").Int())
			_, _ = io.WriteString(w, `{"id":"supplier-task","status":"queued"}`)
		case r.URL.Path == "/v1/videos/supplier-task":
			_, _ = io.WriteString(w, `{"id":"supplier-task","status":"completed","url":"https://cdn.example.invalid/movie.mp4"}`)
		case r.URL.Path == "/v1/videos/supplier-task/content":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = io.WriteString(w, "video-data")
		default:
			w.WriteHeader(http.StatusNotImplemented)
		}
	}))
	t.Cleanup(server.Close)
	groupID := int64(24)
	price := .25
	user := &service.User{ID: 10, Status: service.StatusActive, Balance: 1000}
	group := &service.Group{ID: groupID, Platform: service.PlatformOpenAI, AllowImageGeneration: true, RateMultiplier: 1, ModelPricing: []service.ChannelModelPricing{{Models: []string{"video-model"}, Platform: service.PlatformOpenAI, BillingMode: service.BillingModeVideo, PerRequestPrice: &price}}}
	f.key = &service.APIKey{ID: 20, UserID: 10, User: user, GroupID: &groupID, Group: group, Quota: 1000}
	f.accounts = []service.Account{{ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true, Concurrency: 10, GroupIDs: []int64{groupID}, Credentials: map[string]any{"api_key": "video-key", "base_url": server.URL, "openai_capabilities": []string{"videos"}}}}
	repo := openAIImagesFailoverAccountRepo{accounts: f.accounts}
	users := imageSettlementUserRepo{user: user}
	cfg := &config.Config{RunMode: config.RunModeStandard}
	cfg.Default.RateMultiplier = 1
	concurrency := service.NewConcurrencyService(f.slots)
	billingCache := service.NewBillingCacheService(nil, users, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billingCache.Stop)
	pricing := service.NewBillingService(cfg, nil)
	gateway := service.NewOpenAIGatewayService(repo, nil, f.logs, f.billing, users, nil, nil, f.bindings, cfg, nil, concurrency, pricing, nil, billingCache, videoHandlerHTTP{client: server.Client()}, &service.DeferredService{}, nil, nil, service.NewModelPricingResolver(nil, pricing), nil, nil, nil, nil)
	f.h = NewOpenAIGatewayHandler(gateway, concurrency, billingCache, service.NewAPIKeyService(nil, nil, nil, nil, nil, nil, cfg), nil, nil, nil, nil, cfg)
	f.engine = gin.New()
	f.engine.Use(func(c *gin.Context) {
		key := *f.key
		group := *f.key.Group
		key.Group = &group
		subject := middleware.AuthSubject{UserID: 10, Concurrency: 5}
		switch f.actor {
		case "user":
			subject.UserID = 11
		case "key":
			key.ID = 21
		case "group":
			g := int64(25)
			key.GroupID = &g
			group.ID = g
		case "platform":
			group.Platform = service.PlatformQwen
		}
		c.Set(string(middleware.ContextKeyAPIKey), &key)
		c.Set(string(middleware.ContextKeyUser), subject)
	})
	f.engine.POST("/v1/videos", func(c *gin.Context) {
		if !f.h.TryOpenAIVideoGeneration(c) {
			c.AbortWithStatus(404)
		}
	})
	f.engine.POST("/v1/videos/generations", func(c *gin.Context) {
		if !f.h.TryOpenAIVideoGeneration(c) {
			c.AbortWithStatus(404)
		}
	})
	f.engine.GET("/v1/videos/:request_id", f.h.OpenAIVideoLookup)
	f.engine.GET("/v1/videos/:request_id/content", f.h.OpenAIVideoLookup)
	return f
}

func (f *videoLifecycleFixture) request(method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.engine.ServeHTTP(w, r)
	return w
}

func TestOpenAIVideoHandlerLifecycleOwnershipAndSingleSettlement(t *testing.T) {
	f := newVideoLifecycleFixture(t)
	w := f.request(http.MethodPost, "/v1/videos", `{"model":"video-model","seconds":30,"prompt":"waves"}`)
	require.Equal(t, 200, w.Code, w.Body.String())
	id := gjson.Get(w.Body.String(), "id").String()
	require.True(t, service.IsOpenAIVideoTaskID(id))
	require.Zero(t, f.billing.settlement)
	require.Len(t, f.bindings.pending, 1)
	f.slots.assertReleased(t)
	// Accepted price and multiplier remain immutable when the configured tariff changes.
	newPrice := 9.0
	f.key.Group.ModelPricing[0].PerRequestPrice = &newPrice
	f.key.Group.RateMultiplier = 9
	for range 3 {
		w = f.request(http.MethodGet, "/v1/videos/"+id, "")
		require.Equal(t, 200, w.Code, w.Body.String())
		f.slots.assertReleased(t)
	}
	require.Equal(t, 1, f.billing.settlement)
	require.Equal(t, 7.5, f.billing.lastCmd.BalanceCost)
	require.Equal(t, 30, *f.logs.lastLog.VideoDurationSeconds)
	f.key.Quota = 0
	f.key.RateLimit5h = 100
	accountRate := 9.0
	f.accounts[0].RateMultiplier = &accountRate
	f.accounts[0].Extra = map[string]any{"quota_limit": 500.0}
	w = f.request(http.MethodGet, "/v1/videos/"+id+"/content", "")
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, "video-data", w.Body.String())
	require.Equal(t, 1, f.billing.settlement)
	for _, actor := range []string{"user", "key", "group", "platform"} {
		f.actor = actor
		before := f.upstreamCalls.Load()
		w = f.request(http.MethodGet, "/v1/videos/"+id, "")
		require.Equal(t, 404, w.Code, actor+":"+w.Body.String())
		require.Equal(t, before, f.upstreamCalls.Load())
		f.slots.assertReleased(t)
	}
	f.actor = ""
	f.accounts[0].Credentials["api_key"] = "changed-key"
	before := f.upstreamCalls.Load()
	w = f.request(http.MethodGet, "/v1/videos/"+id, "")
	require.Equal(t, 409, w.Code, w.Body.String())
	require.Equal(t, before, f.upstreamCalls.Load())
	f.slots.assertReleased(t)
}

func TestOpenAIVideoHandlerAliasKeepsAccountPathAndSingleSettlement(t *testing.T) {
	for _, alias := range []string{"/v1/videos", "/v1/videos/generations"} {
		t.Run(alias, func(t *testing.T) {
			f := newVideoLifecycleFixture(t)
			f.accounts[0].Credentials["openai_video_create_path"] = "/v1/videos/generations"
			w := f.request(http.MethodPost, alias, `{"model":"video-model","seconds":30}`)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			require.Equal(t, "/v1/videos/generations", f.createPath)
			id := gjson.Get(w.Body.String(), "id").String()
			require.True(t, service.IsOpenAIVideoTaskID(id))
			require.Zero(t, f.billing.settlement)
			for range 2 {
				w = f.request(http.MethodGet, "/v1/videos/"+id, "")
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			}
			require.Equal(t, 1, f.billing.settlement)
			f.slots.assertReleased(t)
		})
	}
}

func TestOpenAIVideoHandlerConcurrentCompletionAndFailedSettlementRetry(t *testing.T) {
	f := newVideoLifecycleFixture(t)
	w := f.request(http.MethodPost, "/v1/videos", `{"model":"video-model","seconds":30}`)
	require.Equal(t, 200, w.Code, w.Body.String())
	id := gjson.Get(w.Body.String(), "id").String()
	f.billing.failure = errors.New("synthetic transaction rollback")
	w = f.request(http.MethodGet, "/v1/videos/"+id, "")
	require.Equal(t, 503, w.Code, w.Body.String())
	require.NotContains(t, w.Body.String(), "cdn.example.invalid")
	require.NotContains(t, w.Body.String(), "completed")
	require.Zero(t, f.billing.settlement)
	f.billing.failure = nil
	var group sync.WaitGroup
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		group.Add(1)
		go func() { defer group.Done(); results <- f.request(http.MethodGet, "/v1/videos/"+id, "") }()
	}
	group.Wait()
	close(results)
	for response := range results {
		require.Equal(t, 200, response.Code, response.Body.String())
		require.Contains(t, response.Body.String(), "completed")
	}
	require.Equal(t, 1, f.billing.settlement)
	require.Equal(t, 7.5, f.billing.lastCmd.BalanceCost)
	require.Len(t, f.bindings.billed, 0, "new video paths confirm the database instead of treating an in-flight cache claim as settled")
	f.slots.assertReleased(t)
}

func TestOpenAIVideoHandlerRejectsUnpricedAndUnboundAcceptance(t *testing.T) {
	f := newVideoLifecycleFixture(t)
	saved := f.key.Group.ModelPricing
	f.key.Group.ModelPricing = nil
	w := f.request(http.MethodPost, "/v1/videos", `{"model":"video-model","seconds":5}`)
	require.Equal(t, 400, w.Code, w.Body.String())
	require.Zero(t, f.upstreamCalls.Load())
	f.key.Group.ModelPricing = saved
	f.bindings.storeErr = errors.New("synthetic pending persistence failure")
	w = f.request(http.MethodPost, "/v1/videos", `{"model":"video-model","seconds":30}`)
	require.Equal(t, 502, w.Code, w.Body.String())
	require.NotContains(t, w.Body.String(), "video_proxy_")
	require.Equal(t, int32(1), f.upstreamCalls.Load())
	f.slots.assertReleased(t)
}
