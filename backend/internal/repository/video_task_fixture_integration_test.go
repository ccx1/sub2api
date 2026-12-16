//go:build integration

package repository

import (
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func newVideoTaskTestDatabase(t *testing.T) *sql.DB {
	t.Helper()
	raw := os.Getenv("VIDEO_TASK_TEST_DSN")
	if raw == "" {
		t.Skip("requires VIDEO_TASK_TEST_DSN for an isolated PostgreSQL fixture")
	}
	u, err := url.Parse(raw)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", u.Hostname())
	db, err := sql.Open("postgres", raw)
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	schema := pq.QuoteIdentifier("video_fixture_" + strings.ReplaceAll(uuid.NewString(), "-", ""))
	_, err = db.Exec("CREATE SCHEMA " + schema)
	require.NoError(t, err)
	t.Cleanup(func() { _, err := db.Exec("DROP SCHEMA " + schema + " CASCADE"); require.NoError(t, err) })
	_, err = db.Exec("SET search_path TO " + schema)
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE users(id bigint PRIMARY KEY);
CREATE TABLE api_keys(id bigint PRIMARY KEY,user_id bigint,key text,name text,deleted_at timestamptz);
CREATE TABLE usage_logs(id bigserial PRIMARY KEY,user_id bigint,api_key_id bigint,account_id bigint,request_id text,video_count integer,actual_cost numeric(20,10));
INSERT INTO users VALUES (42),(43);
INSERT INTO api_keys VALUES (17,42,'fixture-key','video studio',NULL)`)
	require.NoError(t, err)
	for _, file := range []string{"317_usage_billing_settlement_receipts.sql", "341_video_task_history.sql", "342_video_task_observations.sql"} {
		raw, err := os.ReadFile("../../migrations/" + file)
		require.NoError(t, err)
		_, err = db.Exec(string(raw))
		require.NoError(t, err)
	}
	return db
}
