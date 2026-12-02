package service

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/lottery"
	"github.com/stretchr/testify/require"
)

func TestLotteryPostgresBalanceHistoryFailureRollsBackAndRetries(t *testing.T) {
	client, db := lotteryAdapterDatabase(t)
	ctx := t.Context()
	svc := lottery.NewService(client, db, NewLotteryRewards(client, nil, nil, nil, nil))
	cfg, err := svc.Config(ctx)
	require.NoError(t, err)
	cfg.Enabled, cfg.FragmentRule.Enabled = true, true
	cfg.Prizes = []lottery.Prize{{ID: "cash", Name: "小幸运", Type: lottery.PrizeBalance, Amount: .2, Probability: 100, Enabled: true}}
	cfg, err = svc.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	_, err = svc.GrantChances(ctx, 1, "grant", lottery.GrantRequest{UserID: 2, Count: 1, Reason: "测试"})
	require.NoError(t, err)
	_, err = db.Exec(`ALTER TABLE redeem_codes ADD CONSTRAINT reject_lottery_history CHECK(type NOT IN ('lottery_reward','lottery_exchange'))`)
	require.NoError(t, err)
	batch, err := svc.Draw(ctx, 2, "draw", 1)
	require.NoError(t, err)
	require.Equal(t, "pending", batch.Results[0].Status)
	var balance, recharge float64
	var entries int
	require.NoError(t, db.QueryRow(`SELECT balance,total_recharged FROM users WHERE id=2`).Scan(&balance, &recharge))
	require.Equal(t, float64(-10), balance)
	require.Zero(t, recharge)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM redeem_codes`).Scan(&entries))
	require.Zero(t, entries)
	_, err = db.Exec(`ALTER TABLE redeem_codes DROP CONSTRAINT reject_lottery_history`)
	require.NoError(t, err)
	for _, key := range []string{"retry", "retry", "another-retry"} {
		record, fulfillErr := svc.Fulfill(ctx, 1, batch.Results[0].ID, key)
		require.NoError(t, fulfillErr)
		require.Equal(t, "fulfilled", record.Status)
	}
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM redeem_codes`).Scan(&entries))
	require.Equal(t, 1, entries)
	_, err = db.Exec(`UPDATE lottery_accounts SET fragments=20 WHERE user_id=2;
		ALTER TABLE redeem_codes ADD CONSTRAINT reject_lottery_exchange CHECK(type<>'lottery_exchange')`)
	require.NoError(t, err)
	_, err = svc.Exchange(ctx, 2, "exchange", cfg.FragmentRule.Version)
	require.Error(t, err)
	var fragments, exchanges int
	require.NoError(t, db.QueryRow(`SELECT fragments FROM lottery_accounts WHERE user_id=2`).Scan(&fragments))
	require.Equal(t, 20, fragments)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_exchanges`).Scan(&exchanges))
	require.Zero(t, exchanges)
	_, err = db.Exec(`ALTER TABLE redeem_codes DROP CONSTRAINT reject_lottery_exchange`)
	require.NoError(t, err)
	for range 2 {
		_, err = svc.Exchange(ctx, 2, "exchange", cfg.FragmentRule.Version)
		require.NoError(t, err)
	}
	require.NoError(t, db.QueryRow(`SELECT balance,total_recharged FROM users WHERE id=2`).Scan(&balance, &recharge))
	require.InDelta(t, -8.8, balance, 1e-9)
	require.Zero(t, recharge)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM redeem_codes`).Scan(&entries))
	require.Equal(t, 2, entries)
}
