//go:build integration

package repository

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// 并发状态机需要真实提交；每个场景使用本轮临时实例中的独立空数据库。
func newBillingAuditDatabase(t *testing.T) (*sql.DB, *dbent.Client) {
	t.Helper()
	u, err := url.Parse(os.Getenv("SUB2API_OFFICIAL_TEST_DSN"))
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.True(t, (u.Port() == "55459" && u.Path == "/sub2api_ranxi_20261209") ||
		(u.Port() == "65357" && u.Path == "/sub2api_absorb_20261210"), "only task-owned loopback test databases are allowed")
	name := "sub2api_ranxi_20261209_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = integrationDB.ExecContext(context.Background(), "CREATE DATABASE "+pq.QuoteIdentifier(name))
	require.NoError(t, err)
	u.Path = "/" + name
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() {
		_ = client.Close()
		_ = db.Close()
		_, err := integrationDB.ExecContext(context.Background(), "DROP DATABASE "+pq.QuoteIdentifier(name))
		require.NoError(t, err)
	})
	require.NoError(t, ApplyMigrations(context.Background(), db))
	return db, client
}
