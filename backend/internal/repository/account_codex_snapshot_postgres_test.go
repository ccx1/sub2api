//go:build integration || snapshotpg

package repository

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/accounttimer"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type snapshotPGCache struct {
	service.SchedulerCache
	mu      sync.Mutex
	account *service.Account
	blocked chan struct{}
	release chan struct{}
	once    sync.Once
}

func (c *snapshotPGCache) SetAccount(_ context.Context, account *service.Account) error {
	if c.blocked != nil {
		block := false
		c.once.Do(func() { block = true })
		if block {
			close(c.blocked)
			<-c.release
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.account = account
	return nil
}
func (c *snapshotPGCache) DeleteAccount(context.Context, int64) error { return nil }

func newSnapshotPGRepo(t *testing.T, cache service.SchedulerCache) (*accountRepository, *sql.DB) {
	t.Helper()
	dsn := os.Getenv("SUB2API_SNAPSHOT_TEST_DSN")
	if dsn == "" {
		t.Skip("set SUB2API_SNAPSHOT_TEST_DSN for isolated snapshot PostgreSQL tests")
	}
	parsed, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", parsed.Hostname())
	require.Equal(t, "55441", parsed.Port())
	require.Equal(t, "/billing_snapshot_task", parsed.Path)
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	db.SetMaxOpenConns(12)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	require.NoError(t, client.Schema.Create(context.Background()))
	for _, name := range []string{"036_scheduler_outbox.sql", "152_scheduler_outbox_dedup_key.sql", "153_scheduler_outbox_pending_dedup_key_index_notx.sql"} {
		migration, err := os.ReadFile("../../migrations/" + name)
		require.NoError(t, err)
		_, err = db.ExecContext(context.Background(), string(migration))
		require.NoError(t, err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return &accountRepository{client: client, sql: db, schedulerCache: cache}, db
}

func createSnapshotPGAccount(t *testing.T, repo *accountRepository) int64 {
	t.Helper()
	account, err := repo.client.Account.Create().SetName("synthetic-snapshot").SetPlatform(service.PlatformOpenAI).
		SetType(service.AccountTypeOAuth).SetCredentials(map[string]any{"access_token": "synthetic"}).SetExtra(map[string]any{}).Save(context.Background())
	require.NoError(t, err)
	return account.ID
}

func snapshotPGUpdates(stamp time.Time, fields map[string]any) map[string]any {
	result := map[string]any{"codex_usage_updated_at": stamp.UTC().Format(time.RFC3339Nano)}
	for key, value := range fields {
		result[key] = value
	}
	return result
}

func TestCodexSnapshotPostgresCASPreservesIndependentWindowVersions(t *testing.T) {
	cache := &snapshotPGCache{}
	repo, db := newSnapshotPGRepo(t, cache)
	other := *repo
	other.sql = db
	id := createSnapshotPGAccount(t, repo)
	ctx := context.Background()
	base := time.Now().Add(-time.Hour)
	write := func(r *accountRepository, stamp time.Time, fields map[string]any, expected bool) {
		t.Helper()
		applied, err := r.UpdateCodexUsageSnapshot(ctx, id, snapshotPGUpdates(stamp, fields))
		require.NoError(t, err)
		require.Equal(t, expected, applied)
	}
	write(repo, base, map[string]any{"codex_5h_used_percent": 90.0, "codex_7d_used_percent": 80.0}, true)
	write(&other, base.Add(3*time.Second), map[string]any{"codex_5h_used_percent": 10.0}, true)
	write(repo, base.Add(2*time.Second), map[string]any{"codex_7d_used_percent": 20.0}, true)
	write(repo, base.Add(time.Second), map[string]any{"codex_5h_used_percent": 99.0, "credit_display": "fresh credits"}, false)
	write(&other, base.Add(3*time.Second), map[string]any{"codex_5h_used_percent": 99.0}, false)
	write(&other, base.Add(3*time.Second), map[string]any{"codex_5h_used_percent": 10.0}, true)
	account, err := repo.GetByID(ctx, id)
	require.NoError(t, err)
	require.Equal(t, 10.0, account.Extra["codex_5h_used_percent"])
	require.Equal(t, 20.0, account.Extra["codex_7d_used_percent"])
	require.Equal(t, "fresh credits", account.Extra["credit_display"])
	versions := account.Extra[service.CodexUsageFieldVersionsKey].(map[string]any)
	require.Equal(t, strconv.FormatInt(base.Add(3*time.Second).UnixNano(), 10), versions["codex_5h_used_percent"])
	require.Equal(t, strconv.FormatInt(base.Add(2*time.Second).UnixNano(), 10), versions["codex_7d_used_percent"])
	cache.mu.Lock()
	defer cache.mu.Unlock()
	require.Equal(t, 10.0, cache.account.Extra["codex_5h_used_percent"])
}

func TestCodexSnapshotPostgresPublicationCannotRegressAfterNewWriteCompletes(t *testing.T) {
	cache := &snapshotPGCache{blocked: make(chan struct{}), release: make(chan struct{})}
	repo, _ := newSnapshotPGRepo(t, cache)
	release := func() {
		select {
		case <-cache.release:
		default:
			close(cache.release)
		}
	}
	t.Cleanup(release)
	other := *repo
	id := createSnapshotPGAccount(t, repo)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	base := time.Now().Add(-time.Hour)
	first := make(chan error, 1)
	go func() {
		_, err := repo.UpdateCodexUsageSnapshot(ctx, id, snapshotPGUpdates(base, map[string]any{"codex_5h_used_percent": 90.0}))
		first <- err
	}()
	select {
	case <-cache.blocked:
	case <-ctx.Done():
		t.Fatal("old publication did not start")
	}
	second := make(chan error, 1)
	go func() {
		_, err := other.UpdateCodexUsageSnapshot(ctx, id, snapshotPGUpdates(base.Add(time.Second), map[string]any{"codex_5h_used_percent": 10.0}))
		second <- err
	}()
	select {
	case err := <-second:
		t.Fatalf("new publication bypassed shared account fence: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	release()
	require.NoError(t, <-first)
	require.NoError(t, <-second)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	require.Equal(t, 10.0, cache.account.Extra["codex_5h_used_percent"])
}

func TestCodexSnapshotPostgresOrdinaryEditPreservesUsageAuthenticationAndManualPause(t *testing.T) {
	repo, _ := newSnapshotPGRepo(t, &snapshotPGCache{})
	id := createSnapshotPGAccount(t, repo)
	ctx := context.Background()
	stale, err := repo.GetByID(ctx, id)
	require.NoError(t, err)
	require.True(t, stale.Schedulable)
	stamp := time.Now()
	_, err = repo.UpdateCodexUsageSnapshot(ctx, id, snapshotPGUpdates(stamp, map[string]any{"codex_5h_used_percent": 73.0}))
	require.NoError(t, err)
	require.NoError(t, repo.SetError(ctx, id, "synthetic-auth-error"))
	failed, err := repo.GetByID(ctx, id)
	require.NoError(t, err)
	require.Equal(t, service.StatusError, failed.Status)
	require.True(t, failed.Schedulable, "OAuth error is blocked by status and does not own the manual scheduling switch")
	_, err = repo.client.Account.UpdateOneID(id).SetSchedulable(false).Save(ctx)
	require.NoError(t, err)
	stale.Name = "edited synthetic name"
	editCtx := service.WithPreservedAccountStatus(accounttimer.WithPreservedSchedulable(ctx))
	require.NoError(t, repo.Update(editCtx, stale))
	got, err := repo.GetByID(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "edited synthetic name", got.Name)
	require.Equal(t, service.StatusError, got.Status)
	require.Equal(t, "synthetic-auth-error", got.ErrorMessage)
	require.False(t, got.Schedulable)
	require.Equal(t, 73.0, got.Extra["codex_5h_used_percent"])
	require.Equal(t, service.StatusError, stale.Status, "the returned editor object must expose the committed authentication fence")
	got.Status, got.ErrorMessage = service.StatusActive, ""
	require.NoError(t, repo.Update(accounttimer.WithPreservedSchedulable(ctx), got))
	active, err := repo.GetByID(ctx, id)
	require.NoError(t, err)
	require.Equal(t, service.StatusActive, active.Status)
	require.False(t, active.Schedulable, "explicit authentication recovery must preserve a manual pause")
}
