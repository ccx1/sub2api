//go:build unit

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorStreamPostgresRoundTrip(t *testing.T) {
	db := newChannelMonitorStreamPG(t)
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO channel_monitors(id,name) VALUES(1,'legacy')`)
	require.NoError(t, err)
	migration, err := migrations.FS.ReadFile("332_channel_monitor_stream_probe.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.Exec(string(migration))
		require.NoError(t, err)
	}
	var legacy bool
	require.NoError(t, db.QueryRow(`SELECT stream FROM channel_monitors WHERE id=1`).Scan(&legacy))
	require.False(t, legacy)
	_, err = db.Exec(`SELECT setval(pg_get_serial_sequence('channel_monitors','id'),1)`)
	require.NoError(t, err)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	repo := NewChannelMonitorRepository(client, db)
	monitor := &service.ChannelMonitor{Name: "stream fixture", Provider: "openai", APIMode: "responses", Stream: true,
		Endpoint: "https://example.com", APIKey: "encrypted-fixture", PrimaryModel: "fixture", Enabled: false,
		IntervalSeconds: 60, BodyOverrideMode: "merge", ExtraHeaders: map[string]string{"X-Fixture": "retained"},
		BodyOverride: map[string]any{"temperature": 0.5}}
	require.NoError(t, repo.Create(ctx, monitor))
	loaded, err := repo.GetByID(ctx, monitor.ID)
	require.NoError(t, err)
	require.True(t, loaded.Stream)
	require.Equal(t, monitor.ExtraHeaders, loaded.ExtraHeaders)
	loaded.Stream = false
	require.NoError(t, repo.Update(ctx, loaded))
	loaded, err = repo.GetByID(ctx, monitor.ID)
	require.NoError(t, err)
	require.False(t, loaded.Stream)
	require.Equal(t, monitor.BodyOverride, loaded.BodyOverride)
	require.NoError(t, repo.Delete(ctx, monitor.ID))
}

func newChannelMonitorStreamPG(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("RANXI_MONITOR_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("RANXI_MONITOR_TEST_POSTGRES_URL is unset; isolated PostgreSQL required")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "/codex_ranxi_monitor_test", u.Path)
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	schema := fmt.Sprintf("monitor_stream_%d", time.Now().UnixNano())
	_, err = admin.Exec(`CREATE SCHEMA ` + pq.QuoteIdentifier(schema))
	require.NoError(t, err)
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	t.Cleanup(func() {
		db.Close()
		_, err := admin.Exec(`DROP SCHEMA ` + pq.QuoteIdentifier(schema) + ` CASCADE`)
		require.NoError(t, err)
		admin.Close()
	})
	_, err = db.Exec(monitorStreamFixtureDDL)
	require.NoError(t, err)
	return db
}

const monitorStreamFixtureDDL = `CREATE TABLE channel_monitors (
 id BIGSERIAL PRIMARY KEY, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 name TEXT NOT NULL, provider TEXT NOT NULL DEFAULT 'openai', check_mode TEXT NOT NULL DEFAULT 'probe',
 account_id BIGINT, api_mode TEXT NOT NULL DEFAULT 'chat_completions', endpoint TEXT NOT NULL DEFAULT '',
 api_key_encrypted TEXT NOT NULL DEFAULT '', primary_model TEXT NOT NULL DEFAULT 'fixture',
 extra_models JSONB NOT NULL DEFAULT '[]', group_name TEXT NOT NULL DEFAULT '', enabled BOOLEAN NOT NULL DEFAULT FALSE,
 interval_seconds INTEGER NOT NULL DEFAULT 60, jitter_seconds INTEGER NOT NULL DEFAULT 0, last_checked_at TIMESTAMPTZ,
 created_by BIGINT NOT NULL DEFAULT 0, template_id BIGINT, extra_headers JSONB NOT NULL DEFAULT '{}',
 body_override_mode TEXT NOT NULL DEFAULT 'off', body_override JSONB);`
