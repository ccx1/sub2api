package lottery

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// 仅接受显式配置的隔离测试库，不读取应用配置或业务库地址。
func postgresService(t *testing.T) (*Service, *sql.DB) {
	return postgresServiceMigrations(t, true)
}

func postgresServiceMigrations(t *testing.T, typed bool) (*Service, *sql.DB) {
	t.Helper()
	dsn := os.Getenv("LOTTERY_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("LOTTERY_TEST_POSTGRES_DSN absent; real PostgreSQL concurrency not exercised")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	require.True(t, (u.Scheme == "postgres" || u.Scheme == "postgresql") && strings.HasSuffix(strings.TrimPrefix(u.Path, "/"), "lottery_test"), "only a URL for a dedicated *_lottery_test database is allowed")
	bootstrap, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	require.NoError(t, bootstrap.Ping())
	schema := "lottery_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = bootstrap.Exec(`CREATE SCHEMA ` + pq.QuoteIdentifier(schema))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = bootstrap.Exec(`DROP SCHEMA ` + pq.QuoteIdentifier(schema) + ` CASCADE`)
		_ = bootstrap.Close()
	})
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	db.SetMaxOpenConns(8)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`CREATE TABLE users(id BIGINT PRIMARY KEY,email TEXT NOT NULL,status TEXT NOT NULL DEFAULT 'active',balance NUMERIC(20,8) NOT NULL DEFAULT 0,total_recharged NUMERIC(20,8) NOT NULL DEFAULT 0,deleted_at TIMESTAMPTZ);
	CREATE TABLE payment_orders(user_id BIGINT,order_type TEXT,completed_at TIMESTAMPTZ,amount NUMERIC(20,2),pay_amount NUMERIC(20,2),fee_rate NUMERIC(10,4),refund_amount NUMERIC(20,2),status TEXT,refund_at TIMESTAMPTZ,provider_snapshot JSONB);
	INSERT INTO users(id,email,balance) VALUES(1,'admin@example.com',0),(2,'alice@example.com',-10),(3,'bob@example.com',0)`)
	require.NoError(t, err)
	ddl, err := migrations.FS.ReadFile("318_lottery.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(ddl))
	require.NoError(t, err)
	if typed {
		ddl, err = migrations.FS.ReadFile("319_lottery_fragment_types.sql")
		require.NoError(t, err)
		_, err = db.Exec(string(ddl))
		require.NoError(t, err)
	}
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	rewards := &testRewards{client: client, write: true}
	s := NewService(client, db, rewards)
	s.random = func() (int, error) { return 0, nil }
	return s, db
}

func TestPostgresLastStockConcurrentDrawAndPermanentReplay(t *testing.T) {
	s, db := postgresService(t)
	ctx := context.Background()
	stock := int64(1)
	cfg, err := s.Config(ctx)
	require.NoError(t, err)
	cfg.Enabled = true
	cfg.Prizes = []Prize{{ID: "last", Name: "余额奖", Type: PrizeBalance, Amount: 1, Probability: 100, Stock: &stock, Enabled: true}}
	_, err = s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO lottery_accounts(user_id,granted_chances) VALUES(2,1),(3,1)`)
	require.NoError(t, err)
	var wg sync.WaitGroup
	results := make([]*DrawBatch, 2)
	failures := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func(i int) { defer wg.Done(); results[i], failures[i] = s.Draw(ctx, int64(i+2), "one", 1) }(i)
	}
	wg.Wait()
	for _, err = range failures {
		require.NoError(t, err)
	}
	wins := 0
	for _, batch := range results {
		if batch.Results[0].Won {
			wins++
			require.Equal(t, "fulfilled", batch.Results[0].Status)
		}
	}
	require.Equal(t, 1, wins)
	var awarded, used, draws int64
	require.NoError(t, db.QueryRow(`SELECT awarded FROM lottery_prize_inventory WHERE prize_id='last'`).Scan(&awarded))
	require.Equal(t, int64(1), awarded)
	_, err = s.Draw(ctx, 2, "one", 1)
	require.NoError(t, err)
	require.NoError(t, db.QueryRow(`SELECT SUM(used_chances) FROM lottery_accounts`).Scan(&used))
	require.Equal(t, int64(2), used)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_draws`).Scan(&draws))
	require.Equal(t, int64(2), draws)
	var recharged float64
	require.NoError(t, db.QueryRow(`SELECT SUM(total_recharged) FROM users`).Scan(&recharged))
	require.Zero(t, recharged)
}

func TestPostgresConcurrentExchangeCannotSpendSameFragmentsTwice(t *testing.T) {
	s, db := postgresService(t)
	ctx := context.Background()
	cfg, err := s.Config(ctx)
	require.NoError(t, err)
	cfg.FragmentRule.Enabled = true
	_, err = s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO lottery_accounts(user_id,fragments) VALUES(2,20)`)
	require.NoError(t, err)
	latest, err := s.Config(ctx)
	require.NoError(t, err)
	var wg sync.WaitGroup
	success := make(chan bool, 2)
	for _, key := range []string{"a", "b"} {
		wg.Add(1)
		go func(key string) {
			defer wg.Done()
			_, err := s.Exchange(ctx, 2, key, latest.FragmentRule.Version)
			success <- err == nil
		}(key)
	}
	wg.Wait()
	close(success)
	n := 0
	for ok := range success {
		if ok {
			n++
		}
	}
	require.Equal(t, 1, n)
	var fragments int64
	var balance float64
	require.NoError(t, db.QueryRow(`SELECT fragments FROM lottery_accounts WHERE user_id=2`).Scan(&fragments))
	require.Zero(t, fragments)
	require.NoError(t, db.QueryRow(`SELECT balance FROM users WHERE id=2`).Scan(&balance))
	require.Equal(t, -9.0, balance)
}

func TestPostgresSameUserConcurrentDrawKeysCannotOverspend(t *testing.T) {
	s, db := postgresService(t)
	ctx := context.Background()
	cfg, err := s.Config(ctx)
	require.NoError(t, err)
	cfg.Enabled = true
	_, err = s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO lottery_accounts(user_id,granted_chances) VALUES(2,1)`)
	require.NoError(t, err)
	var wg sync.WaitGroup
	success := make(chan bool, 2)
	for _, key := range []string{"a", "b"} {
		wg.Add(1)
		go func(key string) { defer wg.Done(); _, err := s.Draw(ctx, 2, key, 1); success <- err == nil }(key)
	}
	wg.Wait()
	close(success)
	n := 0
	for ok := range success {
		if ok {
			n++
		}
	}
	require.Equal(t, 1, n)
	var used, draws int64
	require.NoError(t, db.QueryRow(`SELECT used_chances FROM lottery_accounts WHERE user_id=2`).Scan(&used))
	require.Equal(t, int64(1), used)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_draws`).Scan(&draws))
	require.Equal(t, int64(1), draws)
}
