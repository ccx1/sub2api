package service

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/lottery"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func lotteryAdapterDatabase(t *testing.T) (*ent.Client, *sql.DB) {
	t.Helper()
	dsn := os.Getenv("LOTTERY_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("dedicated lottery PostgreSQL test database is not configured")
	}
	address, err := url.Parse(dsn)
	require.NoError(t, err)
	require.True(t, strings.HasSuffix(address.Path, "lottery_test"))
	bootstrap, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	schema := "reward_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = bootstrap.Exec(`CREATE SCHEMA ` + pq.QuoteIdentifier(schema))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = bootstrap.Exec(`DROP SCHEMA ` + pq.QuoteIdentifier(schema) + ` CASCADE`)
		_ = bootstrap.Close()
	})
	query := address.Query()
	query.Set("search_path", schema)
	address.RawQuery = query.Encode()
	db, err := sql.Open("postgres", address.String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`CREATE TABLE users(id BIGINT PRIMARY KEY,email TEXT,status TEXT DEFAULT 'active',balance NUMERIC(20,8),total_recharged NUMERIC(20,8) DEFAULT 0,deleted_at TIMESTAMPTZ,updated_at TIMESTAMPTZ DEFAULT NOW());
CREATE TABLE payment_orders(user_id BIGINT,order_type TEXT,completed_at TIMESTAMPTZ,amount NUMERIC(20,2),pay_amount NUMERIC(20,2),fee_rate NUMERIC(10,4),refund_amount NUMERIC(20,2),status TEXT,refund_at TIMESTAMPTZ,provider_snapshot JSONB);
CREATE TABLE redeem_codes(id BIGSERIAL PRIMARY KEY,code VARCHAR(32) NOT NULL UNIQUE,type VARCHAR(20) NOT NULL DEFAULT 'balance',value NUMERIC(20,8) NOT NULL DEFAULT 0,status VARCHAR(20) NOT NULL DEFAULT 'unused',used_by BIGINT REFERENCES users(id),used_at TIMESTAMPTZ,created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),notes TEXT,expires_at TIMESTAMPTZ,group_id BIGINT,validity_days INT NOT NULL DEFAULT 30);
INSERT INTO users(id,email,balance) VALUES(1,'admin@example.test',0),(2,'owner@example.test',-10)`)
	require.NoError(t, err)
	ddl, err := migrations.FS.ReadFile("318_lottery.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(ddl))
	require.NoError(t, err)
	typedDDL, err := migrations.FS.ReadFile("319_lottery_fragment_types.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(typedDDL))
	require.NoError(t, err)
	historyDDL, err := migrations.FS.ReadFile("320_lottery_balance_history.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(historyDDL))
	require.NoError(t, err)
	return ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db))), db
}

func TestLotteryPostgresRealRewardAdapterAndExchange(t *testing.T) {
	client, db := lotteryAdapterDatabase(t)
	ctx := context.Background()
	svc := lottery.NewService(client, db, NewLotteryRewards(client, nil, nil, nil, nil))
	cfg, err := svc.Config(ctx)
	require.NoError(t, err)
	cfg.Enabled = true
	cfg.FragmentRule.Enabled = true
	cfg.Prizes = []lottery.Prize{{ID: "balance", Name: "余额奖励", Type: lottery.PrizeBalance, Amount: .2, Probability: 100, Enabled: true}}
	cfg, err = svc.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	_, err = svc.GrantChances(ctx, 1, "grant", lottery.GrantRequest{UserID: 2, Count: 1, Reason: "测试补发"})
	require.NoError(t, err)
	batch, err := svc.Draw(ctx, 2, "draw", 1)
	require.NoError(t, err)
	require.Equal(t, "fulfilled", batch.Results[0].Status)
	_, err = svc.Draw(ctx, 2, "draw", 1)
	require.NoError(t, err)
	var balance, recharged float64
	require.NoError(t, db.QueryRow(`SELECT balance,total_recharged FROM users WHERE id=2`).Scan(&balance, &recharged))
	require.InDelta(t, -9.8, balance, 1e-9)
	require.Zero(t, recharged)
	_, err = db.Exec(`UPDATE lottery_accounts SET fragments=20 WHERE user_id=2`)
	require.NoError(t, err)
	_, err = svc.Exchange(ctx, 2, "exchange", cfg.FragmentRule.Version)
	require.NoError(t, err)
	_, err = svc.Exchange(ctx, 2, "exchange", cfg.FragmentRule.Version)
	require.NoError(t, err)
	require.NoError(t, db.QueryRow(`SELECT balance,total_recharged FROM users WHERE id=2`).Scan(&balance, &recharged))
	require.InDelta(t, -8.8, balance, 1e-9)
	require.Zero(t, recharged)
	var fragments, used, draws, exchanges int64
	require.NoError(t, db.QueryRow(`SELECT fragments,used_chances FROM lottery_accounts WHERE user_id=2`).Scan(&fragments, &used))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_draws`).Scan(&draws))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_exchanges`).Scan(&exchanges))
	require.Equal(t, int64(0), fragments)
	require.Equal(t, int64(1), used)
	require.Equal(t, int64(1), draws)
	require.Equal(t, int64(1), exchanges)
	var entries int
	var credited float64
	require.NoError(t, db.QueryRow(`SELECT COUNT(*),SUM(value) FROM redeem_codes WHERE used_by=2 AND status='used'`).Scan(&entries, &credited))
	require.Equal(t, 2, entries)
	require.InDelta(t, 1.2, credited, 1e-9)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM redeem_codes r JOIN lottery_draws d ON r.code='LOTTERY-D-' || d.id::text WHERE r.type='lottery_reward' AND r.used_at=d.fulfilled_at AND r.created_at=d.fulfilled_at AND r.notes='幸运抽奖获得：余额奖励'`).Scan(&entries))
	require.Equal(t, 1, entries)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM redeem_codes r JOIN lottery_exchanges e ON r.code='LOTTERY-E-' || e.id::text WHERE r.type='lottery_exchange' AND r.used_at=e.created_at AND r.created_at=e.created_at AND r.notes LIKE '幸运抽奖碎片兑换：%'`).Scan(&entries))
	require.Equal(t, 1, entries)
}
