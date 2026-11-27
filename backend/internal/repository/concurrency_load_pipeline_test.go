package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestLoadBatchRejectsErrorsAfterMissingWaitKey(t *testing.T) {
	for _, users := range []bool{true, false} {
		t.Run(map[bool]string{true: "users", false: "accounts"}[users], func(t *testing.T) {
			server := miniredis.RunT(t)
			client := redis.NewClient(&redis.Options{Addr: server.Addr()})
			t.Cleanup(func() { _ = client.Close() })
			cache := NewConcurrencyCache(client, 5, 30)
			prefix := accountSlotKeyPrefix
			if users {
				prefix = userSlotKeyPrefix
			}
			server.Set(prefix+"2", "wrong-type")
			if users {
				got, err := cache.GetUsersLoadBatch(context.Background(), []service.UserWithConcurrency{{ID: 1}, {ID: 2}})
				require.Error(t, err)
				require.Nil(t, got)
			} else {
				got, err := cache.GetAccountsLoadBatch(context.Background(), []service.AccountWithConcurrency{{ID: 1}, {ID: 2}})
				require.Error(t, err)
				require.Nil(t, got)
			}
		})
	}
}

func TestLoadBatchMissingWaitIsZeroButMalformedWaitIsUnknown(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	cache := NewConcurrencyCache(client, 5, 30)
	got, err := cache.GetUsersLoadBatch(context.Background(), []service.UserWithConcurrency{{ID: 1}})
	require.NoError(t, err)
	require.Zero(t, got[1].WaitingCount)
	server.Set(waitQueueKeyPrefix+"1", "invalid")
	got, err = cache.GetUsersLoadBatch(context.Background(), []service.UserWithConcurrency{{ID: 1}})
	require.Error(t, err)
	require.Nil(t, got)
}
