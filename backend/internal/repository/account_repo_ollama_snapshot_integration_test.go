//go:build integration

package repository

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type ollamaLocalSnapshotSyncCache struct {
	service.SchedulerCache
	mu       sync.Mutex
	accounts map[int64]*service.Account
}

func (c *ollamaLocalSnapshotSyncCache) SetAccount(_ context.Context, account *service.Account) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.accounts == nil {
		c.accounts = make(map[int64]*service.Account)
	}
	cloned := *account
	c.accounts[account.ID] = &cloned
	return nil
}

func TestOllamaLocalSnapshotPublishesEveryHostAccount(t *testing.T) {
	ctx := context.Background()
	tx := testEntTx(t)
	cache := &ollamaLocalSnapshotSyncCache{}
	repo := newAccountRepositoryWithSQL(tx.Client(), tx, cache)
	ids := []int64{}
	for _, platform := range []string{service.PlatformOpenAI, service.PlatformAnthropic} {
		account := mustCreateAccount(t, tx.Client(), &service.Account{
			Name: "ollama-local-snapshot-" + platform, Platform: platform, Type: service.AccountTypeAPIKey,
			Credentials: map[string]any{"api_key": "shared-synthetic-key", "base_url": "https://ollama.com/v1"},
			Extra: map[string]any{service.OllamaCloudUsageSessionExtraKey: "cipher:synthetic",
				service.OllamaCloudUsageAutoRefreshExtraKey: true},
		})
		ids = append(ids, account.ID)
	}
	anchor, err := repo.GetByID(ctx, ids[0])
	require.NoError(t, err)
	now := time.Now().UTC()
	require.NoError(t, repo.UpdateOllamaCloudUsageSnapshot(ctx, anchor, &service.OllamaCloudUsageSnapshot{
		Status: service.OllamaCloudUsageStatusOK, LastAttemptAt: now, NextRefreshAt: now.Add(time.Hour),
	}))
	cache.mu.Lock()
	defer cache.mu.Unlock()
	for _, id := range ids {
		require.NotNil(t, cache.accounts[id])
		require.Contains(t, cache.accounts[id].Extra, service.OllamaCloudUsageSnapshotExtraKey)
		var count int
		rows, err := tx.Client().QueryContext(ctx, "SELECT count(*) FROM scheduler_outbox WHERE account_id=$1 AND event_type=$2", id,
			service.SchedulerOutboxEventAccountChanged)
		require.NoError(t, err)
		require.True(t, rows.Next())
		require.NoError(t, rows.Scan(&count))
		require.NoError(t, rows.Close())
		require.GreaterOrEqual(t, count, 1)
	}
}
