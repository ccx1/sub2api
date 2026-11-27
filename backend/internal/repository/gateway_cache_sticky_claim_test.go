package repository

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestGatewayCacheStickyClaimConcurrentFirstTurn(t *testing.T) {
	mr := miniredis.RunT(t)
	var won atomic.Int64
	var wg sync.WaitGroup
	for id := int64(1); id <= 20; id++ {
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
			defer client.Close()
			cache := &gatewayCache{rdb: client}
			ok, err := cache.CompareAndSwapSessionAccountID(context.Background(), 9, service.SessionAccountBindingSwap{
				SessionHash: "openai:shared", AccountID: id, TTL: time.Hour,
			})
			if err != nil {
				t.Error(err)
			}
			if ok {
				won.Add(1)
			}
		}(id)
	}
	wg.Wait()
	require.Equal(t, int64(1), won.Load())
	require.True(t, mr.Exists(buildSessionKey(9, "openai:shared")))
	require.False(t, mr.Exists(buildSessionKey(10, "openai:shared")))
}

func TestGatewayCacheStickyClaimLegacyAndStaleWaiter(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	cache := &gatewayCache{rdb: client}
	ctx := context.Background()
	swap := service.SessionAccountBindingSwap{SessionHash: "openai:new", LegacySessionHash: "openai:old", ExpectedAccountID: 7, AccountID: 8,
		TTL: time.Hour, LegacyTTL: time.Minute, ReadLegacy: true, WriteLegacy: true}
	mr.Set(buildSessionKey(9, swap.LegacySessionHash), "7")
	ok, err := cache.CompareAndSwapSessionAccountID(ctx, 9, swap)
	require.NoError(t, err)
	require.True(t, ok)
	for _, key := range []string{swap.SessionHash, swap.LegacySessionHash} {
		value, err := mr.Get(buildSessionKey(9, key))
		require.NoError(t, err)
		require.Equal(t, "8", value)
	}
	swap.AccountID = 9
	ok, err = cache.CompareAndSwapSessionAccountID(ctx, 9, swap)
	require.NoError(t, err)
	require.False(t, ok, "迟到的旧持有者不能覆盖新绑定")
	ok, err = cache.CompareAndDeleteSessionAccountID(ctx, 9, swap)
	require.NoError(t, err)
	require.False(t, ok, "旧候选失效不能删除已迁移的会话")
	swap.ExpectedAccountID, swap.WriteLegacy = 8, false
	ok, err = cache.CompareAndSwapSessionAccountID(ctx, 9, swap)
	require.NoError(t, err)
	require.True(t, ok)
	require.False(t, mr.Exists(buildSessionKey(9, swap.LegacySessionHash)))
	swap.ExpectedAccountID = 9
	ok, err = cache.CompareAndDeleteSessionAccountID(ctx, 9, swap)
	require.NoError(t, err)
	require.True(t, ok)
	require.False(t, mr.Exists(buildSessionKey(9, swap.SessionHash)))
	mr.Set(buildSessionKey(9, swap.SessionHash), "corrupt")
	_, err = cache.CompareAndSwapSessionAccountID(ctx, 9, swap)
	require.Error(t, err)
	client.Close()
	_, err = cache.CompareAndSwapSessionAccountID(ctx, 9, swap)
	require.Error(t, err)
}
