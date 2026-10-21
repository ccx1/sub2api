package repository

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestOpenAICPSProfileRedisCacheCASAndExpiry(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	cache := &gatewayCache{rdb: client}
	ctx := context.Background()
	body, err := cache.GetOpenAICPSProfileCache(ctx)
	require.NoError(t, err)
	require.Empty(t, body)
	stored, err := cache.CompareAndSwapOpenAICPSProfileCache(ctx, nil, []byte("first"), time.Minute)
	require.NoError(t, err)
	require.True(t, stored)
	stored, err = cache.CompareAndSwapOpenAICPSProfileCache(ctx, nil, []byte("stale"), time.Minute)
	require.NoError(t, err)
	require.False(t, stored)
	body, err = cache.GetOpenAICPSProfileCache(ctx)
	require.NoError(t, err)
	require.Equal(t, []byte("first"), body)
	stored, err = cache.CompareAndSwapOpenAICPSProfileCache(ctx, body, []byte("second"), time.Minute)
	require.NoError(t, err)
	require.True(t, stored)
	server.FastForward(time.Minute)
	body, err = cache.GetOpenAICPSProfileCache(ctx)
	require.NoError(t, err)
	require.Empty(t, body)
}
