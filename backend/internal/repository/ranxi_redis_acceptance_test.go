package repository

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func ranxiRealRedis(t *testing.T) *redis.Client {
	t.Helper()
	raw := os.Getenv("SUB2API_RANXI_TEST_REDIS")
	if raw == "" {
		t.Skip("task-owned Redis not requested")
	}
	u, err := url.Parse(raw)
	require.NoError(t, err)
	require.Equal(t, "redis", u.Scheme)
	require.Equal(t, "127.0.0.1:56389", u.Host)
	require.Equal(t, "/15", u.Path)
	options, err := redis.ParseURL(raw)
	require.NoError(t, err)
	c := redis.NewClient(options)
	t.Cleanup(func() { _ = c.Close() })
	require.NoError(t, c.Ping(context.Background()).Err())
	return c
}

func TestRanxiRealRedisInflightAggregateContentionAndExpiry(t *testing.T) {
	rdb := ranxiRealRedis(t)
	ctx := context.Background()
	c := &billingCache{rdb: rdb, inflightAggregationEpoch: "acceptance"}
	userID := time.Now().UnixNano()
	zkey, hkey := billingInflightKeys(userID)
	t.Cleanup(func() { _ = rdb.Del(ctx, zkey, hkey, hkey+":total:acceptance", hkey+":total:rollback").Err() })
	var accepted atomic.Int64
	var wg sync.WaitGroup
	errors := make(chan error, 64)
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ok, _, err := c.ReserveInflightBalance(ctx, userID, fmt.Sprint(i), 1, 10, time.Minute)
			if err != nil {
				errors <- err
			}
			if ok {
				accepted.Add(1)
			}
		}(i)
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		require.NoError(t, err)
	}
	require.EqualValues(t, 10, accepted.Load())
	require.EqualValues(t, 10, rdb.ZCard(ctx, zkey).Val())
	total, err := rdb.Get(ctx, hkey+":total:acceptance").Float64()
	require.NoError(t, err)
	require.InDelta(t, 10, total, 1e-9)
	_, err = rdb.ZAdd(ctx, zkey, redis.Z{Score: 0, Member: rdb.ZRange(ctx, zkey, 0, 0).Val()[0]}).Result()
	require.NoError(t, err)
	ok, sum, err := c.ReserveInflightBalance(ctx, userID, "expired-replacement", 1, 10, time.Minute)
	require.NoError(t, err)
	require.True(t, ok)
	require.InDelta(t, 9, sum, 1e-9)
	// A coordinated rollback writes the legacy keys, then a new epoch rebuilds the total.
	legacy := &billingCache{rdb: rdb}
	require.NoError(t, legacy.ReleaseInflightBalance(ctx, userID, "expired-replacement"))
	c.SetInflightAggregationEpoch("rollback")
	ok, sum, err = c.ReserveInflightBalance(ctx, userID, "after-rollback", 1, 10, time.Minute)
	require.NoError(t, err)
	require.True(t, ok)
	require.InDelta(t, 9, sum, 1e-9)
	cache := &tempUnschedCache{rdb: rdb}
	state := &service.TempUnschedState{StatusCode: 401, UntilUnix: time.Now().Add(time.Hour).Unix()}
	require.NoError(t, cache.SetTempUnsched(ctx, userID, state))
	newer := *state
	newer.StatusCode = 429
	newer.UntilUnix++
	require.NoError(t, cache.SetTempUnsched(ctx, userID, &newer))
	require.NoError(t, cache.DeleteTempUnschedIfMatch(ctx, userID, state))
	got, err := cache.GetTempUnsched(ctx, userID)
	require.NoError(t, err)
	require.Equal(t, 429, got.StatusCode)
	require.NoError(t, cache.DeleteTempUnschedIfMatch(ctx, userID, &newer))
}

func TestRanxiRealRedisInflightWarmCommandBudget(t *testing.T) {
	rdb := ranxiRealRedis(t)
	ctx := context.Background()
	c := &billingCache{rdb: rdb, inflightAggregationEpoch: "warm"}
	id := time.Now().UnixNano()
	zkey, hkey := billingInflightKeys(id)
	t.Cleanup(func() { _ = rdb.Del(ctx, zkey, hkey, hkey+":total:warm").Err() })
	pipe := rdb.Pipeline()
	for i := 0; i < 1000; i++ {
		pipe.ZAdd(ctx, zkey, redis.Z{Score: float64(time.Now().Add(time.Hour).UnixMilli()), Member: strconv.Itoa(i)})
		pipe.HSet(ctx, hkey, strconv.Itoa(i), ".25")
	}
	_, err := pipe.Exec(ctx)
	require.NoError(t, err)
	_, _, err = c.ReserveInflightBalance(ctx, id, "temporary", 1, 1000, time.Hour)
	require.NoError(t, err)
	require.NoError(t, c.ReleaseInflightBalance(ctx, id, "temporary"))
	commands := func() map[string]string {
		info, err := rdb.Info(ctx, "commandstats").Result()
		require.NoError(t, err)
		m := map[string]string{}
		for _, line := range strings.Split(info, "\n") {
			name, rest, ok := strings.Cut(line, ":calls=")
			if ok {
				m[name], _, _ = strings.Cut(rest, ",")
			}
		}
		return m
	}
	before := commands()
	for i := 0; i < 100; i++ {
		ok, sum, err := c.ReserveInflightBalance(ctx, id, "temporary", 1, 1000, time.Hour)
		require.NoError(t, err)
		require.True(t, ok)
		require.InDelta(t, 250, sum, 1e-9)
		require.NoError(t, c.ReleaseInflightBalance(ctx, id, "temporary"))
	}
	after := commands()
	require.Equal(t, before["cmdstat_hvals"], after["cmdstat_hvals"])
	require.Equal(t, before["cmdstat_zrange"], after["cmdstat_zrange"])
}
