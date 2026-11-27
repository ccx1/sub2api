package repository

import (
	"context"
	"database/sql"
	"io/fs"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func openRanxiMigrationDatabase(t *testing.T, variable string) *sql.DB {
	t.Helper()
	dsn := os.Getenv(variable)
	if dsn == "" {
		t.Skip(variable + " requires an isolated local database")
	}
	parsed, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", parsed.Hostname())
	require.Equal(t, "55441", parsed.Port())
	require.True(t, strings.HasPrefix(parsed.Path, "/root_migrations_"), "refuse non-task database")
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.Ping())
	return db
}

func TestRanxiAllMigrationsFreshAndIdempotent(t *testing.T) {
	db := openRanxiMigrationDatabase(t, "RANXI_MIGRATION_TEST_DSN")
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	require.NoError(t, ApplyMigrations(ctx, db), "actual embedded migrations must initialize a new database")
	assertRanxiMigrationRecords(t, db)
	assertRanxiMigrationDefaults(t, db)
	var before int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM schema_migrations").Scan(&before))
	require.NoError(t, ApplyMigrations(ctx, db), "second application must verify checksums without reapplying SQL")
	var after int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM schema_migrations").Scan(&after))
	require.Equal(t, before, after)
	t.Logf("fresh+idempotent verified %d embedded SQL files", after)
}

func TestRanxiMigrationsUpgradeExistingRowsPreservesDefaults(t *testing.T) {
	db := openRanxiMigrationDatabase(t, "RANXI_UPGRADE_TEST_DSN")
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	entries, err := fs.ReadDir(migrations.FS, ".")
	require.NoError(t, err)
	baseline := fstest.MapFS{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		number, err := strconv.Atoi(entry.Name()[:3])
		require.NoError(t, err)
		if number >= 302 {
			continue
		}
		data, err := migrations.FS.ReadFile(entry.Name())
		require.NoError(t, err)
		baseline[entry.Name()] = &fstest.MapFile{Data: data}
	}
	require.NoError(t, applyMigrationsFS(ctx, db, baseline))
	var userID, groupID int64
	require.NoError(t, db.QueryRow(`INSERT INTO users(email,password_hash,balance) VALUES('fixture-migration@example.invalid','fixture-not-a-secret',37.25) RETURNING id`).Scan(&userID))
	require.NoError(t, db.QueryRow(`INSERT INTO groups(name) VALUES('fixture-preserved-group') RETURNING id`).Scan(&groupID))
	_, err = db.Exec(`INSERT INTO api_keys(user_id,key,name,group_id) VALUES($1,'fixture-migration-key','fixture preserved key',$2)`, userID, groupID)
	require.NoError(t, err)
	require.NoError(t, ApplyMigrations(ctx, db))
	assertRanxiMigrationRecords(t, db)
	var allow bool
	var limit int
	var mapping, effort string
	require.NoError(t, db.QueryRow(`SELECT allow_long_context,context_token_limit,model_mapping::text,reasoning_effort FROM api_keys WHERE user_id=$1`, userID).Scan(&allow, &limit, &mapping, &effort))
	require.True(t, allow)
	require.Zero(t, limit)
	require.JSONEq(t, `{}`, mapping)
	require.Empty(t, effort)
	var ultra, surcharge bool
	require.NoError(t, db.QueryRow(`SELECT free_openai_ultrafast,bill_openai_header_timeout_retries FROM groups WHERE id=$1`, groupID).Scan(&ultra, &surcharge))
	require.False(t, ultra)
	require.False(t, surcharge)
	var balance float64
	require.NoError(t, db.QueryRow(`SELECT balance FROM users WHERE id=$1`, userID).Scan(&balance))
	require.Equal(t, 37.25, balance)
	require.NoError(t, ApplyMigrations(ctx, db))
	t.Logf("upgrade from %d baseline SQL files preserves key/group/user semantics", len(baseline))
}

func assertRanxiMigrationRecords(t *testing.T, db *sql.DB) {
	t.Helper()
	entries, err := fs.ReadDir(migrations.FS, ".")
	require.NoError(t, err)
	want := 0
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".sql") {
			want++
		}
	}
	var actual, invalid int
	require.NoError(t, db.QueryRow("SELECT count(*),count(*) FILTER(WHERE length(checksum)<>64) FROM schema_migrations").Scan(&actual, &invalid))
	require.Equal(t, want, actual)
	require.Zero(t, invalid)
	for _, table := range []string{"key_risk_control", "key_risk_events", "key_risk_outbox", "key_risk_outbox_items", "key_risk_recipients", "key_risk_deliveries"} {
		var exists bool
		require.NoError(t, db.QueryRow("SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists))
		require.True(t, exists, table)
	}
}

func assertRanxiMigrationDefaults(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, field := range []struct{ table, column, part string }{
		{"api_keys", "allow_long_context", "true"}, {"api_keys", "context_token_limit", "0"},
		{"groups", "free_openai_ultrafast", "false"}, {"groups", "bill_openai_header_timeout_retries", "false"},
		{"payment_provider_instances", "method_fee_rates", "{}"}, {"openai_totp_rotations", "binding_verified", "false"},
	} {
		var value string
		require.NoError(t, db.QueryRow(`SELECT column_default FROM information_schema.columns WHERE table_schema='public' AND table_name=$1 AND column_name=$2`, field.table, field.column).Scan(&value))
		require.Contains(t, value, field.part)
	}
	var enabled bool
	require.NoError(t, db.QueryRow(`SELECT COALESCE((config->>'enabled')::boolean,false) FROM key_risk_control WHERE singleton`).Scan(&enabled))
	require.False(t, enabled)
}
