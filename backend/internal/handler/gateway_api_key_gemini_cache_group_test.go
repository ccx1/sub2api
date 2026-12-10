//go:build unit

package handler

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func multiGroupGeminiHandlerKey() *service.APIKey {
	primary := int64(1)
	return &service.APIKey{ID: 7, UserID: 3, GroupID: &primary, GroupIDs: []int64{1, 42},
		Group: &service.Group{ID: primary, Platform: service.PlatformGemini, RateMultiplier: .01},
		User:  &service.User{ID: 3, Status: service.StatusActive}}
}

func TestMultiGroupGeminiHandlerFindsOwnerGroupAndPreservesFinalBinding(t *testing.T) {
	repo := &geminiCachedContentHandlerRepoStub{}
	seedGeminiCachedContent(repo, "cacheb", 7, time.Now().Add(time.Hour))
	h := newGeminiCachedContentHandlerForTest(repo)
	key := multiGroupGeminiHandlerKey()
	id, err := h.apiKeyGeminiCacheGroup(context.Background(), key, "cachedContents/cacheb")
	require.NoError(t, err)
	require.EqualValues(t, 42, id)
	selected := *key
	selected.GroupID = &id
	selected.Group = &service.Group{ID: id, Platform: service.PlatformGemini, RateMultiplier: 5}

	c, rec := newGeminiCachedContentTestContext(http.MethodGet, "/v1beta/cachedContents/cacheb", &selected)
	c.Params = gin.Params{{Key: "cacheID", Value: "cacheb"}}
	h.GeminiCachedContentsGet(c)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"name":"cachedContents/cacheb"`)
	require.NotContains(t, rec.Body.String(), "upstream")

	c, _ = newGeminiCachedContentTestContext(http.MethodPost, "/v1beta/models/gemini-3.8-flash:generateContent", &selected)
	body := []byte(`{"cachedContent":"cachedContents/cacheb","contents":[]}`)
	bound, out, ok := h.resolveGeminiCachedContentBinding(c, zap.NewNop(), &selected, "gemini-3.8-flash", body)
	require.True(t, ok)
	require.EqualValues(t, 900, bound.AccountID)
	require.Contains(t, string(out), `"cachedContent":"cachedContents/upstreamcacheb"`)
	require.EqualValues(t, 1, *key.GroupID)
}

func TestMultiGroupGeminiHandlerRejectsForeignAndExpiredCache(t *testing.T) {
	for _, name := range []string{"cross_key", "cross_user", "expired", "malformed", "unknown"} {
		t.Run(name, func(t *testing.T) {
			repo := &geminiCachedContentHandlerRepoStub{}
			record := seedGeminiCachedContent(repo, "cacheb", 7, time.Now().Add(time.Hour))
			h := newGeminiCachedContentHandlerForTest(repo)
			key := multiGroupGeminiHandlerKey()
			requested := "cachedContents/cacheb"
			switch name {
			case "cross_key":
				key.ID++
			case "cross_user":
				key.UserID++
				key.User.ID = key.UserID
			case "expired":
				record.ExpireTime = time.Now().Add(-time.Second)
			case "malformed":
				requested = "cachedContents/../cacheb"
			case "unknown":
				requested = "cachedContents/missing"
			}
			_, err := h.apiKeyGeminiCacheGroup(context.Background(), key, requested)
			require.ErrorIs(t, err, service.ErrGeminiCachedContentNotFound)
		})
	}
}
