//go:build unit

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func remainingPostgresDB(t *testing.T) (*sql.DB, *dbent.Client) {
	t.Helper()
	dsn := os.Getenv("REMAINING_TEST_DSN")
	if dsn == "" {
		t.Skip("需要独立 REMAINING_TEST_DSN")
	}
	base, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	schema := fmt.Sprintf("remaining_test_%d", time.Now().UnixNano())
	_, err = base.Exec(`CREATE SCHEMA ` + schema)
	require.NoError(t, err)
	db, err := sql.Open("postgres", dsn+" search_path="+schema)
	require.NoError(t, err)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close(); _, _ = base.Exec(`DROP SCHEMA ` + schema + ` CASCADE`); _ = base.Close() })
	return db, client
}

func TestGeminiCachedContentPostgresLifecycleAndConcurrentLease(t *testing.T) {
	db, _ := remainingPostgresDB(t)
	ctx := context.Background()
	for _, name := range []string{"299_gemini_cached_contents.sql", "300_gemini_cached_contents_channel_usage.sql", "301_gemini_cached_contents_mutation_lease.sql"} {
		src, err := os.ReadFile(filepath.Join("..", "..", "migrations", name))
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, string(src))
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, string(src))
		require.NoError(t, err, "迁移重复执行保持幂等")
	}
	repo := NewGeminiCachedContentRepository(db)
	now := time.Now().UTC().Truncate(time.Microsecond)
	record := &service.GeminiCachedContent{PublicID: "fixturecache", UserID: 1, APIKeyID: 7, GroupID: 42, AccountID: 99,
		UpstreamName: "cachedContents/upstream-fixture", Model: "gemini-3.8-flash", UpstreamModel: "models/gemini-3.8-flash", TotalTokenCount: 3000,
		ExpireTime: now.Add(time.Hour), ChannelUsage: service.ChannelUsageFields{ChannelID: 5, OriginalModel: "public-alias", BillingModelSource: "requested"}}
	require.NoError(t, repo.Create(ctx, record))
	got, err := repo.GetForOwner(ctx, 7, record.PublicID)
	require.NoError(t, err)
	require.Equal(t, record.ChannelUsage, got.ChannelUsage)
	_, err = repo.GetForOwner(ctx, 8, record.PublicID)
	require.ErrorIs(t, err, service.ErrGeminiCachedContentNotFound)
	list, err := repo.ListForOwner(ctx, 7, 42, now, 0, 1)
	require.NoError(t, err)
	require.Len(t, list, 1)
	list, err = repo.ListForOwner(ctx, 7, 43, now, 0, 1)
	require.NoError(t, err)
	require.Empty(t, list)
	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			ok, e := repo.BeginMutation(ctx, record.ID, record.ExpireTime, "winning-token", time.Minute)
			require.NoError(t, e)
			if ok {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	require.EqualValues(t, 1, wins.Load())
	require.ErrorIs(t, repo.CommitMutation(ctx, record.ID, "stale-token", now), service.ErrGeminiCachedContentMutationConflict)
	_, err = db.ExecContext(ctx, `UPDATE gemini_cached_contents SET mutation_lease_until=NOW()-INTERVAL '1 second' WHERE id=$1`, record.ID)
	require.NoError(t, err)
	stale, err := repo.ListStaleMutations(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, []int64{record.ID}, stale)
	taken, err := repo.TakeOverStaleMutation(ctx, record.ID, "recovered-token", time.Minute)
	require.NoError(t, err)
	require.Equal(t, record.ID, taken.ID)
	require.ErrorIs(t, repo.CommitMutation(ctx, record.ID, "winning-token", now), service.ErrGeminiCachedContentMutationConflict)
	require.NoError(t, repo.CommitMutation(ctx, record.ID, "recovered-token", now.Add(2*time.Hour)))
	require.NoError(t, repo.SoftDelete(ctx, record.ID))
	_, err = repo.GetForOwner(ctx, 7, record.PublicID)
	require.ErrorIs(t, err, service.ErrGeminiCachedContentNotFound)
}

func TestGroupI18nPostgresPersistenceAndEmptyReplacement(t *testing.T) {
	db, client := remainingPostgresDB(t)
	ctx := context.Background()
	require.NoError(t, client.Schema.Create(ctx))
	repo := newGroupRepositoryWithSQL(client, db)
	group := &service.Group{Name: "原名称", Description: "原说明", Platform: service.PlatformGemini, RateMultiplier: 1, Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard,
		I18n: service.GroupI18n{"en": {Name: "Translated", Description: "Description"}}}
	require.NoError(t, repo.Create(ctx, group))
	got, err := repo.GetByID(ctx, group.ID)
	require.NoError(t, err)
	require.Equal(t, group.I18n, got.I18n)
	got.I18n = service.GroupI18n{}
	require.NoError(t, repo.Update(ctx, got))
	reloaded, err := repo.GetByID(ctx, group.ID)
	require.NoError(t, err)
	require.Empty(t, reloaded.I18n)
	require.Equal(t, "原名称", reloaded.Name)
}
