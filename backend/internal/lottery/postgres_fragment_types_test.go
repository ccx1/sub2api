package lottery

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
)

func setupTypedFragments(t *testing.T) (*Service, *sql.DB, *Config) {
	t.Helper()
	s, db := postgresService(t)
	cfg := typedFragmentConfig()
	cfg.Version = 1
	saved, err := s.SaveConfig(context.Background(), 1, cfg)
	require.NoError(t, err)
	return s, db, saved
}

func walletBalance(t *testing.T, db *sql.DB, userID int64, id string) int64 {
	t.Helper()
	var value int64
	err := db.QueryRow(`SELECT balance FROM lottery_fragment_wallets WHERE user_id=$1 AND fragment_id=$2`, userID, id).Scan(&value)
	if err == sql.ErrNoRows {
		return 0
	}
	require.NoError(t, err)
	return value
}

func TestPostgresTypedDrawAndMultiLevelFragmentExchange(t *testing.T) {
	s, db, cfg := setupTypedFragments(t)
	ctx := context.Background()
	cfg.Enabled = true
	cfg.Prizes = []Prize{{ID: "A-award", Name: "青铜奖", Type: PrizeFragment, FragmentID: "A", FragmentCount: 100, Probability: 100, Enabled: true}}
	cfg, err := s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO lottery_accounts(user_id,fragments,granted_chances) VALUES(2,37,1);INSERT INTO lottery_fragment_wallets(user_id,fragment_id,balance) VALUES(2,'B',9),(3,'A',9999)`)
	require.NoError(t, err)
	batch, err := s.Draw(ctx, 2, "A", 1)
	require.NoError(t, err)
	require.Equal(t, "A", batch.Results[0].Prize.FragmentID)
	require.Equal(t, "青铜碎片", batch.Results[0].Prize.FragmentName)
	require.Equal(t, int64(100), walletBalance(t, db, 2, "A"))
	require.Equal(t, int64(9), walletBalance(t, db, 2, "B"))
	require.Equal(t, int64(37), batch.Account.Fragments)
	first, err := s.ExchangeByRule(ctx, 2, "A-B", "a-b", cfg.FragmentRules[0].Version)
	require.NoError(t, err)
	require.Equal(t, PrizeFragment, first.RewardType)
	require.Zero(t, first.Balance)
	require.Equal(t, "A", first.SourceFragmentID)
	require.Equal(t, "B", *first.TargetFragmentID)
	require.Equal(t, int64(1), first.TargetFragmentCount)
	require.Equal(t, int64(0), walletBalance(t, db, 2, "A"))
	require.Equal(t, int64(10), walletBalance(t, db, 2, "B"))
	require.Zero(t, s.rewards.(*testRewards).calls)
	second, err := s.ExchangeByRule(ctx, 2, "B-usd", "b-usd", cfg.FragmentRules[1].Version)
	require.NoError(t, err)
	require.Equal(t, 2.0, second.Balance)
	require.Equal(t, int64(0), walletBalance(t, db, 2, "B"))
	var balance, recharged float64
	var entries, fragments, used int64
	require.NoError(t, db.QueryRow(`SELECT balance,total_recharged FROM users WHERE id=2`).Scan(&balance, &recharged))
	require.Equal(t, -8.0, balance)
	require.Zero(t, recharged)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_wallet_entries WHERE user_id=2`).Scan(&entries))
	require.Equal(t, int64(4), entries)
	require.NoError(t, db.QueryRow(`SELECT fragments,used_chances FROM lottery_accounts WHERE user_id=2`).Scan(&fragments, &used))
	require.Equal(t, int64(37), fragments)
	require.Equal(t, int64(1), used)
	replay, err := s.ExchangeByRule(ctx, 2, "A-B", "a-b", first.RuleVersion)
	require.NoError(t, err)
	require.True(t, replay.Replayed)
	require.Equal(t, first.ID, replay.ID)
	page, err := s.Exchanges(ctx, 2, ListFilter{PageSize: 10})
	require.NoError(t, err)
	require.Len(t, page.Items, 2)
	require.Equal(t, "白银碎片", page.Items[0].SourceFragmentName)
	require.Equal(t, "白银碎片", page.Items[1].TargetFragmentName)
	_, err = s.ExchangeByRule(ctx, 2, "cannot-use-other-user", "a-b", first.RuleVersion)
	require.ErrorContains(t, err, "不足")
	require.Equal(t, int64(9999), walletBalance(t, db, 3, "A"))
}

func TestPostgresTypedDisabledRemovedTypesKeepAssetsAndNames(t *testing.T) {
	s, db, cfg := setupTypedFragments(t)
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO lottery_accounts(user_id,fragments) VALUES(2,7);INSERT INTO lottery_fragment_wallets(user_id,fragment_id,balance) VALUES(2,'A',120),(2,'B',9)`)
	require.NoError(t, err)
	cfg.FragmentRules = []FragmentExchangeRule{}
	cfg.FragmentTypes = []FragmentType{}
	cfg, err = s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	loaded, err := s.Config(ctx)
	require.NoError(t, err)
	require.Empty(t, loaded.FragmentTypes)
	require.Empty(t, loaded.FragmentRules)
	require.False(t, loaded.FragmentRule.Enabled)
	state, err := s.Current(ctx, 2)
	require.NoError(t, err)
	require.Equal(t, int64(7), state.Account.Fragments)
	require.Len(t, state.Account.FragmentWallets, 3)
	balances := map[string]int64{}
	for _, w := range state.Account.FragmentWallets {
		require.False(t, w.Enabled)
		balances[w.FragmentID] = w.Balance
		if w.FragmentID == "A" {
			require.Equal(t, "青铜碎片", w.FragmentName)
		}
	}
	require.Equal(t, map[string]int64{DefaultFragmentID: 7, "A": 120, "B": 9}, balances)
	_, err = s.ExchangeByRule(ctx, 2, "removed", "a-b", 1)
	require.Error(t, err)
	_, err = s.Exchange(ctx, 2, "legacy-disabled", 1)
	require.Error(t, err)
	require.Equal(t, int64(120), walletBalance(t, db, 2, "A"))
	require.Equal(t, int64(9), walletBalance(t, db, 2, "B"))
	var ledger int64
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_wallet_entries`).Scan(&ledger))
	require.Zero(t, ledger)
}
