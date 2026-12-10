//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func multiGroupGeminiCacheFixture(t *testing.T) (*APIKeyService, *GeminiCachedContentService, *APIKey, *GeminiCachedContent) {
	t.Helper()
	svc, key, _ := runtimeGroupFixture()
	groups := svc.groupRepo.(routeGroupRepo).groups
	groups[1].Platform, groups[1].RateMultiplier = PlatformGemini, .01
	groups[2].Platform, groups[2].RateMultiplier = PlatformGemini, 5
	repo := newGeminiCachedContentRepoStub()
	record := &GeminiCachedContent{PublicID: "cacheb", UserID: key.UserID, APIKeyID: key.ID,
		GroupID: 2, AccountID: 900, ExpireTime: time.Now().Add(time.Hour)}
	require.NoError(t, repo.Create(context.Background(), record))
	cache := NewGeminiCachedContentService(repo, nil, &config.Config{Gateway: config.GatewayConfig{GeminiExplicitCacheEnabled: true}})
	svc.SetGeminiCacheGroupResolver(cache.APIKeyGroupForCachedContent)
	return svc, cache, key, record
}

func TestMultiGroupGeminiCachePinsResourceGroupOverLowerPrice(t *testing.T) {
	svc, cache, key, record := multiGroupGeminiCacheFixture(t)
	selected, err := svc.SelectGeminiCacheGroup(context.Background(), key, record.PublicName())
	require.NoError(t, err)
	require.EqualValues(t, 2, *selected.GroupID)
	require.EqualValues(t, 1, *key.GroupID)
	resolved, err := cache.Resolve(context.Background(), selected.ID, selected.GroupID, record.PublicName())
	require.NoError(t, err)
	require.EqualValues(t, 900, resolved.AccountID)
	_, err = cache.Resolve(context.Background(), key.ID, key.GroupID, record.PublicName())
	require.ErrorIs(t, err, ErrGeminiCachedContentNotFound)
}

func TestMultiGroupGeminiCacheRejectsRevokedDisabledAndForeignOwners(t *testing.T) {
	for _, name := range []string{"revoked", "disabled", "cross_key", "cross_user", "expired", "unknown"} {
		t.Run(name, func(t *testing.T) {
			svc, _, key, record := multiGroupGeminiCacheFixture(t)
			requested := record.PublicName()
			switch name {
			case "revoked":
				key.GroupIDs = []int64{1}
			case "disabled":
				svc.groupRepo.(routeGroupRepo).groups[2].Status = StatusDisabled
			case "cross_key":
				key.ID++
			case "cross_user":
				key.UserID++
				key.User.ID = key.UserID
			case "expired":
				record.ExpireTime = time.Now().Add(-time.Second)
			case "unknown":
				requested = "cachedContents/missing"
			}
			_, err := svc.SelectGeminiCacheGroup(context.Background(), key, requested)
			require.Error(t, err)
		})
	}
}

func TestAPIKeyGeminiCacheParserUsesCanonicalAndRejectsAmbiguousNames(t *testing.T) {
	for _, input := range []struct{ id, body string }{
		{id: "cacheb"}, {id: "cachedContents/cacheb"},
		{body: `{"cachedContent":"cachedContents/cacheb"}`},
		{body: `{"generateContentRequest":{"cachedContent":"cachedContents/cacheb"}}`},
	} {
		name, err := GeminiCacheGroupRequestName(input.id, []byte(input.body))
		require.NoError(t, err)
		require.Equal(t, "cachedContents/cacheb", name)
	}
	name, err := GeminiCacheGroupRequestName("", []byte(`{"contents":[]}`))
	require.NoError(t, err)
	require.Empty(t, name)
	for _, body := range []string{
		`{"cachedContent":"cachedContents/../../x"}`,
		`{"cachedContent":12}`,
		`{"cachedContent":"cachedContents/cacheb","cachedContent":"cachedContents/cacheb"}`,
		`{"cachedContent":"cachedContents/cacheb","generateContentRequest":{"cachedContent":"cachedContents/other"}}`,
		`{"cached_content":"cachedContents/cacheb"}`,
	} {
		_, err = GeminiCacheGroupRequestName("", []byte(body))
		require.Error(t, err)
	}
}

func TestMultiGroupGeminiCachePreservesAgentSnapshotAndFailsClosed(t *testing.T) {
	svc, _, key, _ := multiGroupGeminiCacheFixture(t)
	svc.userGroupRateRepo = routeGroupRates{agents: map[int64]*AgentBillingSnapshot{
		2: {GroupID: 2, CustomerRateMultiplier: .5, SellMultiplier: 3},
	}}
	selected, err := svc.SelectGeminiCacheGroup(context.Background(), key, "cachedContents/cacheb")
	require.NoError(t, err)
	require.NotNil(t, selected.AgentPricing)
	require.EqualValues(t, 2, selected.AgentPricing.GroupID)
	svc.groupPolicy = func(context.Context) (bool, error) { return false, errors.New("store down") }
	_, err = svc.SelectGeminiCacheGroup(context.Background(), key, "cachedContents/cacheb")
	require.Error(t, err)
}
