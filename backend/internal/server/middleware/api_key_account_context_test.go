//go:build unit

package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type accountPolicyCatalogRepo struct {
	service.AccountRepository
}

func (accountPolicyCatalogRepo) ListSchedulableByGroupID(context.Context, int64) ([]service.Account, error) {
	return []service.Account{
		{ID: 7, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, GroupIDs: []int64{42},
			Credentials: map[string]any{"model_mapping": map[string]any{"allowed-fixture-model": "allowed-fixture-model"}}},
		{ID: 8, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, GroupIDs: []int64{42},
			Credentials: map[string]any{"model_mapping": map[string]any{"outside-fixture-model": "outside-fixture-model"}}},
	}, nil
}

func accountPolicyMiddleware(google bool, keys *service.APIKeyService, cfg *config.Config) gin.HandlerFunc {
	if google {
		return APIKeyAuthWithSubscriptionGoogle(keys, nil, cfg)
	}
	return gin.HandlerFunc(NewAPIKeyAuthMiddleware(keys, nil, cfg))
}

func accountPolicyRequest(method, path, credential string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(`{"model":"fixture-model"}`))
	req.Header.Set("x-api-key", credential)
	req.Header.Set("x-goog-api-key", credential)
	return req
}

func TestAPIKeyAccountPolicySingleGroupHTTPAndGoogleReachRealCatalog(t *testing.T) {
	for _, google := range []bool{false, true} {
		t.Run(map[bool]string{false: "standard", true: "google"}[google], func(t *testing.T) {
			key := queueAuthTestKey(service.StatusActive, 0)
			key.AllowedAccountIDs = []int64{7}
			cfg := &config.Config{RunMode: config.RunModeSimple}
			repo := &stubApiKeyRepo{getByKey: func(context.Context, string) (*service.APIKey, error) { return key, nil }}
			keys := service.NewAPIKeyService(repo, nil, nil, nil, nil, nil, cfg)
			catalog := service.NewGatewayService(accountPolicyCatalogRepo{}, nil, nil, nil, nil, nil, nil, nil, cfg,
				nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
			router := gin.New()
			router.Use(accountPolicyMiddleware(google, keys, cfg))
			router.GET("/v1/models", func(c *gin.Context) {
				ctx := c.Request.Context()
				require.True(t, service.HasAPIKeyQueueAuthRevalidator(ctx), "无限 Key 也必须有 fresh 复核")
				require.True(t, service.APIKeyAccountAllowed(ctx, &service.Account{ID: 7, GroupIDs: []int64{999}}), "仅装名单不改变单组 SimpleMode 的旧组范围")
				require.False(t, service.APIKeyAccountAllowed(ctx, &service.Account{ID: 8, GroupIDs: []int64{42}}))
				c.JSON(http.StatusOK, catalog.GetAvailableModels(ctx, key.GroupID, service.PlatformOpenAI))
			})
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, accountPolicyRequest(http.MethodGet, "/v1/models", key.Key))
			require.Equal(t, http.StatusOK, rec.Code)
			require.JSONEq(t, `["allowed-fixture-model"]`, rec.Body.String())
		})
	}
}

type accountPolicyHTTPWaitCache struct {
	service.ConcurrencyCache
	ready    atomic.Bool
	released atomic.Int32
}

func (s *accountPolicyHTTPWaitCache) AcquireAccountSlot(context.Context, int64, int, string) (bool, error) {
	return s.ready.Load(), nil
}

func (s *accountPolicyHTTPWaitCache) ReleaseAccountSlot(context.Context, int64, string) error {
	s.released.Add(1)
	return nil
}

func TestAPIKeyAccountPolicyHTTPUnlimitedWaitRevalidatesInitialAndNewConstraint(t *testing.T) {
	for _, google := range []bool{false, true} {
		for _, restricted := range []bool{false, true} {
			t.Run(map[bool]string{false: "standard", true: "google"}[google]+"/initial="+map[bool]string{false: "empty", true: "restricted"}[restricted], func(t *testing.T) {
				runAccountPolicyHTTPWait(t, google, restricted)
			})
		}
	}
}

func runAccountPolicyHTTPWait(t *testing.T, google, restricted bool) {
	t.Helper()
	var current atomic.Pointer[service.APIKey]
	initial := queueAuthTestKey(service.StatusActive, 0)
	if restricted {
		initial.AllowedAccountIDs = []int64{7}
	}
	current.Store(initial)
	cfg := &config.Config{RunMode: config.RunModeSimple}
	repo := &stubApiKeyRepo{getByKey: func(context.Context, string) (*service.APIKey, error) { return current.Load(), nil }}
	keys := service.NewAPIKeyService(repo, nil, nil, nil, nil, nil, cfg)
	waiting, resume := make(chan struct{}), make(chan struct{})
	slots := &accountPolicyHTTPWaitCache{}
	concurrency := service.NewConcurrencyService(slots)
	var sent atomic.Int32
	router := gin.New()
	router.Use(accountPolicyMiddleware(google, keys, cfg))
	router.POST("/v1/responses", func(c *gin.Context) {
		first, err := concurrency.AcquireAccountSlot(c.Request.Context(), 7, 1)
		require.NoError(t, err)
		require.False(t, first.Acquired)
		close(waiting)
		select {
		case <-resume:
		case <-c.Request.Context().Done():
			return
		}
		acquired, err := concurrency.AcquireAccountSlot(c.Request.Context(), 7, 1)
		require.NoError(t, err)
		require.True(t, acquired.Acquired)
		defer acquired.ReleaseFunc()
		_, installed, err := concurrency.RevalidateAPIKeyQueueTurn(c.Request.Context())
		require.True(t, installed)
		if err != nil {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		sent.Add(1)
		c.Status(http.StatusOK)
	})
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req := accountPolicyRequest(http.MethodPost, "/v1/responses", initial.Key).WithContext(ctx)
	go func() {
		defer close(done)
		router.ServeHTTP(rec, req)
	}()
	select {
	case <-waiting:
	case <-done:
		t.Fatalf("鉴权没有到达账号等待路径：%d %s", rec.Code, rec.Body.String())
	case <-ctx.Done():
		t.Fatal("鉴权或账号等待超时")
	}
	updated := queueAuthTestKey(service.StatusActive, 0)
	updated.AllowedAccountIDs = []int64{8}
	current.Store(updated)
	keys.InvalidateAuthCacheByKey(context.Background(), initial.Key)
	slots.ready.Store(true)
	close(resume)
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("账号等待后的权限复核未返回")
	}
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Zero(t, sent.Load(), "账号等待期间新增/改变名单后不得转发")
	require.Equal(t, int32(1), slots.released.Load())
}
