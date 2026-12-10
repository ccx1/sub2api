//go:build unit

package repository

import (
	"context"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

type schedulerCacheAfterMGetMutationHook struct {
	key      string
	once     sync.Once
	mutate   func()
	observed any
}

func (h *schedulerCacheAfterMGetMutationHook) DialHook(next redis.DialHook) redis.DialHook {
	return next
}

func (h *schedulerCacheAfterMGetMutationHook) afterRead(cmd redis.Cmder) {
	values, ok := cmd.(*redis.SliceCmd)
	if !ok || cmd.Name() != "mget" || cmd.Err() != nil {
		return
	}
	for index, arg := range cmd.Args()[1:] {
		if arg == h.key && index < len(values.Val()) && values.Val()[index] != nil {
			h.once.Do(func() { h.observed = values.Val()[index]; h.mutate() })
			return
		}
	}
}

func (h *schedulerCacheAfterMGetMutationHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		err := next(ctx, cmd)
		if err == nil {
			h.afterRead(cmd)
		}
		return err
	}
}

func (h *schedulerCacheAfterMGetMutationHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		err := next(ctx, cmds)
		if err == nil {
			for _, cmd := range cmds {
				h.afterRead(cmd)
			}
		}
		return err
	}
}

func TestSchedulerCacheMetadataPlatformChangedAfterPlanningInvalidatesGlobalRevision(t *testing.T) {
	ctx := context.Background()
	cache, server, recorder := newSchedulerCacheMemoUnit(t, 1)
	a := memoTestAccount(981, "initial-anthropic")
	_, err := cache.writeAccountIDs(ctx, []service.Account{a})
	require.NoError(t, err)
	key := schedulerAccountMetaKey("981")
	before, err := cache.rdb.Get(ctx, key).Result()
	require.NoError(t, err)
	intermediate := a
	intermediate.Platform = service.PlatformGemini
	_, meta, err := marshalSchedulerCacheAccount(intermediate)
	require.NoError(t, err)
	hook := &schedulerCacheAfterMGetMutationHook{key: key, mutate: func() { server.Set(key, string(meta)) }}
	cache.rdb.AddHook(hook)
	a.Name = "renamed-anthropic"
	recorder.reset()
	ids, err := cache.writeAccountIDs(ctx, []service.Account{a})
	require.NoError(t, err)
	require.Equal(t, []int64{981}, ids)
	require.Equal(t, before, hook.observed, "实际MGET读完后另一写入者才切换平台")
	require.Equal(t, 1, recorder.countPrefix("getset "+key), "正常读回路径也须读取写入时的实际旧平台")
	require.NotEmpty(t, memoRevision(t, cache, schedulerAccountMetaRevisionKey), "中间平台的旧bucket必须全局失效")
	actual, err := cache.GetAccount(ctx, a.ID)
	require.NoError(t, err)
	require.Equal(t, a.Name, actual.Name)
	require.Equal(t, service.PlatformAnthropic, actual.Platform)
}
