package lottery

import (
	"context"
	"errors"
	"sync"
	"testing"

	app "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestPostgresTypedConcurrentSourceSpendAndPermanentRuleReplay(t *testing.T) {
	s, db, cfg := setupTypedFragments(t)
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO lottery_accounts(user_id) VALUES(2);INSERT INTO lottery_fragment_wallets(user_id,fragment_id,balance) VALUES(2,'A',100),(2,'B',0)`)
	require.NoError(t, err)
	var wg sync.WaitGroup
	results := make([]*ExchangeRecord, 2)
	failures := make([]error, 2)
	for i, key := range []string{"a", "b"} {
		wg.Add(1)
		go func(i int, key string) {
			defer wg.Done()
			results[i], failures[i] = s.ExchangeByRule(ctx, 2, key, "a-b", cfg.FragmentRules[0].Version)
		}(i, key)
	}
	wg.Wait()
	wins := 0
	winnerKey := ""
	var record *ExchangeRecord
	for i, err := range failures {
		if err == nil {
			wins++
			record = results[i]
			winnerKey = []string{"a", "b"}[i]
		} else {
			require.ErrorContains(t, err, "不足")
		}
	}
	require.Equal(t, 1, wins)
	require.Equal(t, int64(0), walletBalance(t, db, 2, "A"))
	require.Equal(t, int64(1), walletBalance(t, db, 2, "B"))
	var entries, ops int64
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_wallet_entries`).Scan(&entries))
	require.Equal(t, int64(2), entries)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_operations`).Scan(&ops))
	require.Equal(t, int64(1), ops)
	cfg.FragmentRules[0].Enabled = false
	_, err = s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	replay, err := s.ExchangeByRule(ctx, 2, winnerKey, "a-b", record.RuleVersion)
	require.NoError(t, err)
	require.True(t, replay.Replayed)
	require.Equal(t, record.ID, replay.ID)
	_, err = s.ExchangeByRule(ctx, 2, winnerKey, "b-usd", record.RuleVersion)
	require.Equal(t, 409, app.Code(err))
	_, err = s.ExchangeByRule(ctx, 2, "new-disabled", "a-b", record.RuleVersion)
	require.ErrorContains(t, err, "暂停")
}

func TestPostgresTypedTargetFailureRollsBackBothLedgersAndWallets(t *testing.T) {
	s, db, cfg := setupTypedFragments(t)
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO lottery_accounts(user_id) VALUES(2);INSERT INTO lottery_fragment_wallets(user_id,fragment_id,balance) VALUES(2,'A',100),(2,'B',9007199254740991)`)
	require.NoError(t, err)
	_, err = s.ExchangeByRule(ctx, 2, "rollback", "a-b", cfg.FragmentRules[0].Version)
	require.ErrorContains(t, err, "安全范围")
	require.Equal(t, int64(100), walletBalance(t, db, 2, "A"))
	require.Equal(t, int64(9007199254740991), walletBalance(t, db, 2, "B"))
	for _, table := range []string{"lottery_wallet_entries", "lottery_exchanges", "lottery_operations"} {
		var count int64
		require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM `+table).Scan(&count))
		require.Zero(t, count, table)
	}
	_, err = db.Exec(`UPDATE lottery_fragment_wallets SET balance=0 WHERE user_id=2 AND fragment_id='B'`)
	require.NoError(t, err)
	got, err := s.ExchangeByRule(ctx, 2, "rollback", "a-b", cfg.FragmentRules[0].Version)
	require.NoError(t, err)
	require.Equal(t, PrizeFragment, got.RewardType)
}

func TestPostgresTypedBalanceRewardFailureRollsBackSource(t *testing.T) {
	s, db, cfg := setupTypedFragments(t)
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO lottery_accounts(user_id) VALUES(2);INSERT INTO lottery_fragment_wallets(user_id,fragment_id,balance) VALUES(2,'B',10)`)
	require.NoError(t, err)
	rewards := s.rewards.(*testRewards)
	rewards.grantErr = errors.New("typed reward failure")
	_, err = s.ExchangeByRule(ctx, 2, "rollback-balance", "b-usd", cfg.FragmentRules[1].Version)
	require.ErrorContains(t, err, "typed reward failure")
	require.Equal(t, int64(10), walletBalance(t, db, 2, "B"))
	var balance float64
	require.NoError(t, db.QueryRow(`SELECT balance FROM users WHERE id=2`).Scan(&balance))
	require.Equal(t, -10.0, balance)
	var count int64
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_wallet_entries`).Scan(&count))
	require.Zero(t, count)
	rewards.grantErr = nil
	record, err := s.ExchangeByRule(ctx, 2, "rollback-balance", "b-usd", cfg.FragmentRules[1].Version)
	require.NoError(t, err)
	require.Equal(t, 2.0, record.Balance)
}

func TestPostgresTypedWalletLockOrderAndReversedConfiguration(t *testing.T) {
	s, db, cfg := setupTypedFragments(t)
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO lottery_accounts(user_id) VALUES(2);INSERT INTO lottery_fragment_wallets(user_id,fragment_id,balance) VALUES(2,'A',100),(2,'B',10)`)
	require.NoError(t, err)
	var wg sync.WaitGroup
	failures := make([]error, 2)
	for i, ids := range [][]string{{"A", "B"}, {"B", "A"}} {
		wg.Add(1)
		go func(i int, ids []string) {
			defer wg.Done()
			failures[i] = s.withTx(ctx, func(txCtx context.Context) error { _, err := s.lockFragmentWallets(txCtx, 2, ids...); return err })
		}(i, ids)
	}
	wg.Wait()
	for _, err := range failures {
		require.NoError(t, err)
	}
	cfg.FragmentRules[0].Enabled = false
	cfg.FragmentRules = append(cfg.FragmentRules, FragmentExchangeRule{ID: "b-a", Name: "反向合成", Enabled: true, SourceFragmentID: "B", Required: 1, RewardType: PrizeFragment, TargetFragmentID: stringPointer("A"), TargetFragmentCount: 100})
	cfg, err = s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	_, err = s.ExchangeByRule(ctx, 2, "reversed", "b-a", cfg.FragmentRules[2].Version)
	require.NoError(t, err)
	require.Equal(t, int64(200), walletBalance(t, db, 2, "A"))
	require.Equal(t, int64(9), walletBalance(t, db, 2, "B"))
}
