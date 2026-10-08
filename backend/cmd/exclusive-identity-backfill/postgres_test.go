package main

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func identityPostgres(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("QUALITY_ADMISSION_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("isolated PostgreSQL test URL is not configured")
	}
	parsed, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", parsed.Hostname())
	require.Equal(t, "/codex_quality_admission_test", parsed.Path)
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	schema := fmt.Sprintf("exclusive_identity_cli_%d", time.Now().UnixNano())
	_, err = admin.ExecContext(t.Context(), `CREATE SCHEMA `+pq.QuoteIdentifier(schema))
	require.NoError(t, err)
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	db, err := sql.Open("postgres", parsed.String())
	require.NoError(t, err)
	t.Cleanup(func() {
		db.Close()
		_, cleanupErr := admin.Exec(`DROP SCHEMA ` + pq.QuoteIdentifier(schema) + ` CASCADE`)
		require.NoError(t, cleanupErr)
		admin.Close()
	})
	_, err = db.ExecContext(t.Context(), identityFixtureDDL)
	require.NoError(t, err)
	return db
}

const identityFixtureDDL = `CREATE TABLE accounts (
 id BIGINT PRIMARY KEY,platform TEXT NOT NULL,type TEXT NOT NULL,status TEXT NOT NULL,
 schedulable BOOLEAN NOT NULL,credentials JSONB NOT NULL,deleted_at TIMESTAMPTZ);
 CREATE TABLE shared_pool_accounts (
 account_id BIGINT PRIMARY KEY REFERENCES accounts(id),owner_user_id BIGINT NOT NULL,
 enabled BOOLEAN NOT NULL,admin_disabled BOOLEAN NOT NULL,exclusive_mode BOOLEAN NOT NULL,
 upstream_identity TEXT,upstream_identity_source TEXT,identity_released BOOLEAN NOT NULL,
 updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW());
 CREATE UNIQUE INDEX unique_identity ON shared_pool_accounts(upstream_identity)
 WHERE upstream_identity IS NOT NULL AND NOT identity_released;`

func insertIdentityFixture(t *testing.T, db *sql.DB, a accountRecord) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), `INSERT INTO accounts(id,platform,type,status,schedulable,credentials)
 VALUES($1,$2,$3,$4,$5,$6::jsonb)`, a.id, a.platform, a.kind, a.status, a.schedulable, a.credentials)
	require.NoError(t, err)
	if !a.hostedID.Valid {
		return
	}
	_, err = db.ExecContext(t.Context(), `INSERT INTO shared_pool_accounts(account_id,owner_user_id,enabled,
 admin_disabled,exclusive_mode,upstream_identity,upstream_identity_source,identity_released)
 VALUES($1,$2,$3,$4,$5,NULLIF($6,''),$7,$8)`, a.id, a.owner.Int64, a.enabled, a.disabled,
		a.exclusive, a.identity, a.source, a.released)
	require.NoError(t, err)
}

func TestPostgresPreviewApplyAndUniqueConflictAreLossless(t *testing.T) {
	db := identityPostgres(t)
	accounts := []accountRecord{identityFixture(1, "first"), identityFixture(2, "duplicate"), identityFixture(3, "duplicate"),
		identityFixture(4, "admin"), identityFixture(5, "missing"), identityFixture(6, "occupied"), identityFixture(7, "last")}
	accounts[2].hostedID = sql.NullInt64{}
	accounts[3].identity, accounts[3].source = accounts[3].parsed, "admin"
	accounts[4].credentials, accounts[4].parsed = `{}`, ""
	for _, a := range accounts {
		insertIdentityFixture(t, db, a)
	}
	deleted := identityFixture(9, "occupied")
	deleted.identity = deleted.parsed
	insertIdentityFixture(t, db, deleted)
	_, err := db.ExecContext(t.Context(), `UPDATE accounts SET deleted_at=NOW() WHERE id=$1`, deleted.id)
	require.NoError(t, err)
	preview, err := executeBackfill(t.Context(), db, false)
	require.NoError(t, err)
	require.Equal(t, 7, preview.Scanned)
	var filled int
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM shared_pool_accounts WHERE upstream_identity IS NOT NULL`).Scan(&filled))
	require.Equal(t, 2, filled, "预览不能写入任何身份")
	report, err := executeBackfill(t.Context(), db, true)
	require.NoError(t, err)
	for i, status := range []string{"applied", "duplicate", "duplicate", "existing_admin", "identity_missing", "skipped_unique_conflict", "applied"} {
		require.Equal(t, status, report.Accounts[i].Status)
	}
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM shared_pool_accounts WHERE upstream_identity IS NOT NULL`).Scan(&filled))
	require.Equal(t, 4, filled, "只增加两个正确身份；唯一冲突不回滚其它合法项")
	current, err := scanAccounts(t.Context(), db)
	require.NoError(t, err)
	require.Equal(t, "admin", current[3].source)
	require.Equal(t, accounts[3].identity, current[3].identity)
	require.Empty(t, current[5].identity)
}

func TestPostgresApplyRechecksCredentialsChangedSincePreview(t *testing.T) {
	db := identityPostgres(t)
	a := identityFixture(1, "original")
	insertIdentityFixture(t, db, a)
	original, err := scanAccounts(t.Context(), db)
	require.NoError(t, err)
	changed := identityFixture(1, "replacement")
	_, err = db.ExecContext(t.Context(), `UPDATE accounts SET credentials=$2::jsonb WHERE id=$1`, a.id, changed.credentials)
	require.NoError(t, err)
	report, err := applyBackfill(t.Context(), db, original, classifyAccounts(original))
	require.NoError(t, err)
	require.Equal(t, "skipped_changed", report.Accounts[0].Status)
	var identity string
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT COALESCE(upstream_identity,'') FROM shared_pool_accounts WHERE account_id=$1`, a.id).Scan(&identity))
	require.Empty(t, identity)
}
