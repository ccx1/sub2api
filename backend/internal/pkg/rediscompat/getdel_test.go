package rediscompat

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestGetDelStringLifecycle(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	for _, value := range []string{"", "single-use", "binary\x00\xffvalue"} {
		require.NoError(t, client.Set(t.Context(), "value", value, time.Minute).Err())
		got, err := GetDel(t.Context(), client, "value")
		require.NoError(t, err)
		require.Equal(t, []byte(value), got)
		require.False(t, server.Exists("value"))
		_, err = GetDel(t.Context(), client, "value")
		require.ErrorIs(t, err, redis.Nil)
	}
	_, err := GetDel(t.Context(), client, "missing")
	require.ErrorIs(t, err, redis.Nil)
	require.NoError(t, client.Set(t.Context(), "expired", "old-value", time.Minute).Err())
	server.FastForward(2 * time.Minute)
	_, err = GetDel(t.Context(), client, "expired")
	require.ErrorIs(t, err, redis.Nil)
	require.NoError(t, client.RPush(t.Context(), "list", "first", "second").Err())
	_, err = GetDel(t.Context(), client, "list")
	require.ErrorContains(t, err, "WRONGTYPE")
	values, err := client.LRange(t.Context(), "list", 0, -1).Result()
	require.NoError(t, err)
	require.Equal(t, []string{"first", "second"}, values)
}

func TestGetDelConcurrentConsumersTakeValueOnce(t *testing.T) {
	server := miniredis.RunT(t)
	server.Set("claim", "one-time-credential")
	type outcome struct {
		value []byte
		err   error
	}
	results := make(chan outcome, 24)
	start := make(chan struct{})
	var workers sync.WaitGroup
	for range 24 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			client := redis.NewClient(&redis.Options{Addr: server.Addr()})
			defer client.Close()
			<-start
			value, err := GetDel(context.Background(), client, "claim")
			results <- outcome{value, err}
		}()
	}
	close(start)
	workers.Wait()
	close(results)
	claimed, missing := 0, 0
	for result := range results {
		if result.err == nil {
			claimed++
			require.Equal(t, []byte("one-time-credential"), result.value)
		} else {
			missing++
			require.ErrorIs(t, result.err, redis.Nil)
		}
	}
	require.Equal(t, 1, claimed)
	require.Equal(t, 23, missing)
	require.False(t, server.Exists("claim"))
}

func TestGetDelCanceledRequestDoesNotConsume(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	require.NoError(t, client.Ping(t.Context()).Err())
	require.NoError(t, client.Set(t.Context(), "pending", "keep-until-consumed", time.Minute).Err())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := GetDel(ctx, client, "pending")
	require.ErrorIs(t, err, context.Canceled)
	got, err := GetDel(t.Context(), client, "pending")
	require.NoError(t, err)
	require.Equal(t, []byte("keep-until-consumed"), got)
}
