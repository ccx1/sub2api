//go:build integration

package repository

import (
	"context"
	"database/sql"
	"log"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/alicebob/miniredis/v2"
	redisclient "github.com/redis/go-redis/v9"
)

// 只接受本轮显式创建的 loopback 测试库；未设置时继续使用原 Docker 集成环境。
func runOfficialLoopbackIntegration(m *testing.M) (int, bool) {
	dsn := os.Getenv("SUB2API_OFFICIAL_TEST_DSN")
	if dsn == "" {
		return 0, false
	}
	u, err := url.Parse(dsn)
	allowedDatabase := err == nil && (strings.HasPrefix(u.Path, "/sub2api_official_20261118_") ||
		(u.Path == "/sub2api_key_multigroup_20261210" && u.Port() == "54032") ||
		(u.Path == "/sub2api_absorb_20261210" && u.Port() == "65357") ||
		strings.HasPrefix(u.Path, "/sub2api_official_20261121_") ||
		u.Path == "/sub2api_official_20261124" ||
		(u.Path == "/sub2api_official_20261129" && u.Port() == "55449") ||
		(u.Path == "/sub2api_official_20261202" && u.Port() == "55452") ||
		(u.Path == "/sub2api_ranxi_20261130" && u.Port() == "55450") ||
		(u.Path == "/sub2api_ranxi_20261126" && u.Port() == "55447") ||
		(u.Path == "/sub2api_ranxi_20261128" && u.Port() == "55448"))
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") ||
		u.Hostname() != "127.0.0.1" || !allowedDatabase {
		log.Printf("refusing a non-disposable official integration database")
		return 1, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := timezone.Init("UTC"); err != nil {
		log.Print(err)
		return 1, true
	}
	db, err := openSQLWithRetry(ctx, dsn, 10*time.Second)
	if err != nil {
		log.Print(err)
		return 1, true
	}
	defer func() { _ = db.Close() }()
	if err := ApplyMigrations(ctx, db); err != nil {
		log.Printf("isolated official migrations: %v", err)
		return 1, true
	}
	return runOfficialLoopbackTests(m, dsn, db), true
}

func runOfficialLoopbackTests(m *testing.M, dsn string, db *sql.DB) int {
	server, err := miniredis.Run()
	if err != nil {
		log.Print(err)
		return 1
	}
	defer server.Close()
	integrationDSN, integrationDB = dsn, db
	integrationEntClient = dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	defer func() { _ = integrationEntClient.Close() }()
	integrationRedis = redisclient.NewClient(&redisclient.Options{Addr: server.Addr()})
	defer func() { _ = integrationRedis.Close() }()
	return m.Run()
}
