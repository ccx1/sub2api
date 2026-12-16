//go:build integration

package cyberevidence

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func evidencePostgres(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("CYBER_EVIDENCE_TEST_DSN")
	if dsn == "" {
		t.Skip("requires CYBER_EVIDENCE_TEST_DSN pointing to a disposable PostgreSQL database")
	}
	endpoint, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Contains(t, []string{"postgres", "postgresql"}, endpoint.Scheme)
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close()) })
	schema := fmt.Sprintf("cyber_evidence_test_%d", time.Now().UnixNano())
	_, err = admin.Exec("CREATE SCHEMA " + pq.QuoteIdentifier(schema))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := admin.Exec("DROP SCHEMA " + pq.QuoteIdentifier(schema) + " CASCADE")
		require.NoError(t, err)
	})
	params := endpoint.Query()
	params.Set("search_path", schema)
	endpoint.RawQuery = params.Encode()
	db, err := sql.Open("postgres", endpoint.String())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	_, err = db.Exec(`CREATE TABLE users(id BIGINT PRIMARY KEY, deleted_at TIMESTAMPTZ);
CREATE TABLE settings(key TEXT PRIMARY KEY, value TEXT, updated_at TIMESTAMPTZ DEFAULT NOW());
CREATE TABLE content_moderation_logs(id BIGINT PRIMARY KEY, user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
request_id TEXT DEFAULT '', endpoint TEXT DEFAULT '', model TEXT DEFAULT '', created_at TIMESTAMPTZ DEFAULT NOW(), action TEXT DEFAULT 'cyber_policy');`)
	require.NoError(t, err)
	migration, err := os.ReadFile("../../migrations/340_cyber_policy_evidence.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.Exec(string(migration))
		require.NoError(t, err)
	}
	return db
}

func TestCyberEvidencePostgresLifecycle(t *testing.T) {
	db := evidencePostgres(t)
	store := NewSQLStore(db)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	createLog := func(id int64, ageInHours int) {
		t.Helper()
		_, err := db.ExecContext(ctx, "INSERT INTO users(id) VALUES ($1)", id)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `INSERT INTO content_moderation_logs(id,user_id,evidence_status,created_at)
VALUES ($1,$1,'pending',NOW()-($2 * INTERVAL '1 hour'))`, id, ageInHours)
		require.NoError(t, err)
	}
	save := func(id int64) error {
		return store.Save(ctx, id, Prepared{Ciphertext: "encrypted-test-fixture", RedactionVersion: "v1"}, 7)
	}
	count := func(id int64) int {
		t.Helper()
		var n int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM cyber_policy_evidence WHERE log_id=$1", id).Scan(&n))
		return n
	}
	get := func(id int64) Record {
		t.Helper()
		r, err := store.Get(ctx, id)
		require.NoError(t, err)
		return r
	}

	t.Run("retention applies immediately before cleanup", func(t *testing.T) {
		require.NoError(t, store.SaveConfig(ctx, Config{Enabled: true, RetentionDays: 7}))
		createLog(1, 48)
		createLog(2, 1)
		require.NoError(t, save(1))
		require.NoError(t, save(2))
		prior := get(1)
		require.Equal(t, "saved", prior.Status)
		require.Equal(t, "encrypted-test-fixture", prior.Ciphertext)
		require.NoError(t, store.SaveConfig(ctx, Config{Enabled: true, RetentionDays: 1}))
		expired := get(1)
		require.Equal(t, "expired", expired.Status)
		require.Empty(t, expired.Ciphertext)
		require.WithinDuration(t, prior.ExpiresAt.Add(-6*24*time.Hour), *expired.ExpiresAt, time.Second)
		active := get(2)
		require.Equal(t, "saved", active.Status)
		require.WithinDuration(t, active.OccurredAt.Add(24*time.Hour), *active.ExpiresAt, time.Second)
		_, err := store.Cleanup(ctx, 1)
		require.NoError(t, err)
		require.Zero(t, count(1))
		require.Equal(t, 1, count(2))
	})
	t.Run("user hard deletion prevents a delayed save", func(t *testing.T) {
		createLog(3, 0)
		_, err := db.ExecContext(ctx, "DELETE FROM users WHERE id=$1", 3)
		require.NoError(t, err)
		require.ErrorIs(t, save(3), ErrNotFound)
		require.Zero(t, count(3))
		require.Empty(t, get(3).Ciphertext)
	})
	t.Run("deleting owner hides and removes existing snapshot", func(t *testing.T) {
		createLog(4, 0)
		createLog(5, 0)
		require.NoError(t, save(4))
		require.NoError(t, save(5))
		_, err := db.ExecContext(ctx, "DELETE FROM users WHERE id=$1", 4)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, "UPDATE users SET deleted_at=NOW() WHERE id=$1", 5)
		require.NoError(t, err)
		for _, id := range []int64{4, 5} {
			r := get(id)
			require.Equal(t, "unavailable", r.Status)
			require.Empty(t, r.Ciphertext)
		}
		require.Zero(t, count(4))
		_, err = store.Cleanup(ctx, 1)
		require.NoError(t, err)
		require.Zero(t, count(5))
	})
	t.Run("deletion survives delayed and concurrent writes", func(t *testing.T) {
		createLog(6, 0)
		require.NoError(t, store.Delete(ctx, 6))
		require.ErrorIs(t, save(6), ErrNotFound)
		require.Zero(t, count(6))
		createLog(7, 0)
		ready := make(chan struct{})
		result := make(chan error, 1)
		go func() { <-ready; result <- save(7) }()
		close(ready)
		require.NoError(t, store.Delete(ctx, 7))
		if err := <-result; err != nil {
			require.ErrorIs(t, err, ErrNotFound)
		}
		require.Equal(t, "deleted", get(7).Status)
		require.Zero(t, count(7))
	})
}
