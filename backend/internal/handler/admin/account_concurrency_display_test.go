//go:build unit

package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type displayConcurrencyCache struct {
	service.ConcurrencyCache
	counts map[int64]int
	err    error
}

func (c *displayConcurrencyCache) GetAccountConcurrencyBatch(ctx context.Context, ids []int64) (map[int64]int, error) {
	return c.counts, c.err
}

func displayConcurrencyRouter(cache *service.ConcurrencyService) (*gin.Engine, *stubAdminService) {
	gin.SetMode(gin.TestMode)
	admin := newStubAdminService()
	admin.accounts = []service.Account{{ID: 1, Concurrency: 4}, {ID: 2, Concurrency: 4}}
	h := &AccountHandler{adminService: admin, concurrencyService: cache}
	router := gin.New()
	router.GET("/accounts", h.List)
	router.GET("/accounts/:id", h.GetByID)
	return router, admin
}

func readDisplayCounts(t *testing.T, router *gin.Engine, path, etag string) (map[int64]any, *httptest.ResponseRecorder) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("If-None-Match", etag)
	router.ServeHTTP(rec, req)
	counts := map[int64]any{}
	if rec.Code != http.StatusOK {
		return counts, rec
	}
	var body struct {
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	for _, item := range body.Data.Items {
		count, exists := item["current_concurrency"]
		require.True(t, exists, "unknown must be explicit null")
		counts[int64(item["id"].(float64))] = count
	}
	return counts, rec
}

func TestAccountConcurrencyDisplayListUnknownAndZero(t *testing.T) {
	for _, path := range []string{"/accounts?lite=0", "/accounts?lite=1", "/accounts?lite=1&platform=openai&status=active&group=7"} {
		t.Run(path, func(t *testing.T) {
			cache := &displayConcurrencyCache{counts: map[int64]int{1: 0, 2: 3}}
			router, admin := displayConcurrencyRouter(service.NewConcurrencyService(cache))
			counts, rec := readDisplayCounts(t, router, path, "")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Equal(t, float64(0), counts[1])
			require.Equal(t, float64(3), counts[2])
			etag := rec.Header().Get("ETag")
			_, cached := readDisplayCounts(t, router, path, etag)
			require.Equal(t, http.StatusNotModified, cached.Code)
			cache.err = errors.New("cache unavailable")
			counts, rec = readDisplayCounts(t, router, path, etag)
			require.Equal(t, http.StatusOK, rec.Code)
			require.Nil(t, counts[1])
			require.Nil(t, counts[2])
			require.NotEqual(t, etag, rec.Header().Get("ETag"))
			cache.err = nil
			delete(cache.counts, 2)
			counts, rec = readDisplayCounts(t, router, path, "")
			require.Equal(t, http.StatusOK, rec.Code)
			require.Nil(t, counts[1], "incomplete snapshots must not masquerade as successful observations")
			require.Nil(t, counts[2])
			cache.counts[2] = 0
			counts, rec = readDisplayCounts(t, router, path, rec.Header().Get("ETag"))
			require.Equal(t, http.StatusOK, rec.Code)
			require.Equal(t, float64(0), counts[2])
			if admin.lastListAccounts.platform != "" {
				require.Equal(t, "openai", admin.lastListAccounts.platform)
				require.Equal(t, int64(7), admin.lastListAccounts.groupID)
			}
		})
	}
}

func TestAccountConcurrencyDisplayDetailAndMissingCache(t *testing.T) {
	for _, svc := range []*service.ConcurrencyService{nil, service.NewConcurrencyService(nil)} {
		router, _ := displayConcurrencyRouter(svc)
		for _, path := range []string{"/accounts?lite=0", "/accounts?lite=1", "/accounts/1"} {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), `"current_concurrency":null`)
		}
	}
	cache := &displayConcurrencyCache{counts: map[int64]int{1: 0}}
	router, _ := displayConcurrencyRouter(service.NewConcurrencyService(cache))
	for _, fail := range []bool{false, true} {
		if fail {
			cache.err = errors.New("cache unavailable")
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/accounts/1", nil))
		require.Equal(t, http.StatusOK, rec.Code)
		var body struct {
			Data map[string]any `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		if fail {
			require.Nil(t, body.Data["current_concurrency"])
		} else {
			require.Equal(t, float64(0), body.Data["current_concurrency"])
		}
	}
}

func TestAccountConcurrencyDisplayReadRemainsBoundedAfterRequestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cache := &displayConcurrencyContextCache{}
	h := &AccountHandler{concurrencyService: service.NewConcurrencyService(cache)}
	require.Equal(t, map[int64]int{1: 0}, h.accountConcurrencyForDisplay(ctx, []int64{1}))
	require.True(t, cache.observed)
}

type displayConcurrencyContextCache struct {
	service.ConcurrencyCache
	observed bool
}

func (c *displayConcurrencyContextCache) GetAccountConcurrencyBatch(ctx context.Context, _ []int64) (map[int64]int, error) {
	deadline, ok := ctx.Deadline()
	c.observed = ok && time.Until(deadline) > 0 && time.Until(deadline) <= 3*time.Second && ctx.Err() == nil
	return map[int64]int{1: 0}, nil
}
