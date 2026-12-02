package lottery

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	app "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestPostgresTenDrawStockFragmentsDisplayAndPrivateHistory(t *testing.T) {
	s, db := postgresService(t)
	ctx := context.Background()
	stock, displayStock := int64(3), int64(1)
	cfg, err := s.Config(ctx)
	require.NoError(t, err)
	cfg.Enabled = true
	cfg.Prizes = []Prize{
		{ID: "grand", Name: "展示大奖", Type: PrizeCustom, Description: "自定义奖品", Stock: &displayStock, Enabled: true, DisplayOnly: true},
		{ID: "balance", Name: "余额", Type: PrizeBalance, Amount: 1, Probability: 50, Stock: &stock, Enabled: true},
		{ID: "fragment", Name: "碎片", Type: PrizeFragment, FragmentCount: 2, Probability: 50, Enabled: true},
		{ID: "none", Name: "谢谢参与", Type: PrizeNone, Probability: 0, Enabled: true},
	}
	_, err = s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO lottery_accounts(user_id,granted_chances) VALUES(2,10)`)
	require.NoError(t, err)
	rolls := []int{0, 0, 0, 0, 0, 5000, 5000, 5000, 5000, 5000}
	index := 0
	s.random = func() (int, error) { v := rolls[index%len(rolls)]; index++; return v, nil }
	batch, err := s.Draw(ctx, 2, "ten", 10)
	require.NoError(t, err)
	require.Len(t, batch.Results, 10)
	counts := map[string]int{}
	for _, r := range batch.Results {
		counts[r.Prize.Type]++
		if r.Won {
			require.Equal(t, "fulfilled", r.Status)
		}
		require.NotEqual(t, "grand", r.Prize.ID)
	}
	require.Equal(t, map[string]int{PrizeBalance: 3, PrizeFragment: 5, PrizeNone: 2}, counts)
	var fragments, used, entries, awarded, displayAwarded int64
	var balance, recharged float64
	require.NoError(t, db.QueryRow(`SELECT fragments,used_chances FROM lottery_accounts WHERE user_id=2`).Scan(&fragments, &used))
	require.Equal(t, int64(10), fragments)
	require.Equal(t, int64(10), used)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_wallet_entries WHERE user_id=2`).Scan(&entries))
	require.Equal(t, int64(5), entries)
	require.NoError(t, db.QueryRow(`SELECT awarded FROM lottery_prize_inventory WHERE prize_id='balance'`).Scan(&awarded))
	require.Equal(t, int64(3), awarded)
	require.NoError(t, db.QueryRow(`SELECT awarded FROM lottery_prize_inventory WHERE prize_id='grand'`).Scan(&displayAwarded))
	require.Zero(t, displayAwarded)
	require.NoError(t, db.QueryRow(`SELECT balance,total_recharged FROM users WHERE id=2`).Scan(&balance, &recharged))
	require.Equal(t, -7.0, balance)
	require.Zero(t, recharged)
	page, err := s.Records(ctx, 2, ListFilter{UserID: 3, PageSize: 3})
	require.NoError(t, err)
	require.Equal(t, int64(10), page.Total)
	require.Len(t, page.Items, 3)
	require.Equal(t, int64(4), page.Pages)
	other, err := s.Records(ctx, 3, ListFilter{UserID: 2})
	require.NoError(t, err)
	require.Empty(t, other.Items)
	winners, err := s.Winners(ctx, 100)
	require.NoError(t, err)
	require.Len(t, winners, 8)
	raw, err := json.Marshal(winners)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "alice@example.com")
	require.NotContains(t, string(raw), "user_id")
	state, err := s.Current(ctx, 2)
	require.NoError(t, err)
	require.Len(t, state.Config.Prizes, 4)
	require.Equal(t, "grand", state.Config.Prizes[0].ID)
	require.Equal(t, int64(1), *state.Config.Prizes[0].Stock)
}

func TestPostgresExchangeFailureRollsBackRealWalletRewardAndIdempotency(t *testing.T) {
	s, db := postgresService(t)
	ctx := context.Background()
	cfg, err := s.Config(ctx)
	require.NoError(t, err)
	cfg.FragmentRule.Enabled = true
	cfg, err = s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO lottery_accounts(user_id,fragments) VALUES(2,20)`)
	require.NoError(t, err)
	rewards := s.rewards.(*testRewards)
	rewards.grantErr = errors.New("forced reward failure after balance update")
	_, err = s.Exchange(ctx, 2, "retryable", cfg.FragmentRule.Version)
	require.ErrorContains(t, err, "forced reward failure")
	var fragments, exchanges, operations, entries int64
	var balance float64
	require.NoError(t, db.QueryRow(`SELECT fragments FROM lottery_accounts WHERE user_id=2`).Scan(&fragments))
	require.Equal(t, int64(20), fragments)
	require.NoError(t, db.QueryRow(`SELECT balance FROM users WHERE id=2`).Scan(&balance))
	require.Equal(t, -10.0, balance)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_exchanges`).Scan(&exchanges))
	require.Zero(t, exchanges)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_operations`).Scan(&operations))
	require.Zero(t, operations)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_wallet_entries`).Scan(&entries))
	require.Zero(t, entries)
	rewards.grantErr = nil
	record, err := s.Exchange(ctx, 2, "retryable", cfg.FragmentRule.Version)
	require.NoError(t, err)
	require.Equal(t, "fulfilled", record.Status)
	require.NoError(t, db.QueryRow(`SELECT fragments FROM lottery_accounts WHERE user_id=2`).Scan(&fragments))
	require.Zero(t, fragments)
	require.NoError(t, db.QueryRow(`SELECT balance FROM users WHERE id=2`).Scan(&balance))
	require.Equal(t, -9.0, balance)
	replay, err := s.Exchange(ctx, 2, "retryable", cfg.FragmentRule.Version)
	require.NoError(t, err)
	require.True(t, replay.Replayed)
	require.Equal(t, record.ID, replay.ID)
}

func TestPostgresConcurrentSameKeyAndPausedPermanentReplay(t *testing.T) {
	s, db := postgresService(t)
	ctx := context.Background()
	cfg, err := s.Config(ctx)
	require.NoError(t, err)
	cfg.Enabled = true
	_, err = s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO lottery_accounts(user_id,granted_chances) VALUES(2,1)`)
	require.NoError(t, err)
	const requests = 12
	results := make([]*DrawBatch, requests)
	failures := make([]error, requests)
	var wg sync.WaitGroup
	for i := range requests {
		wg.Add(1)
		go func(i int) { defer wg.Done(); results[i], failures[i] = s.Draw(ctx, 2, "permanent", 1) }(i)
	}
	wg.Wait()
	for _, err := range failures {
		require.NoError(t, err)
	}
	replayed := 0
	for _, r := range results {
		require.Equal(t, results[0].ID, r.ID)
		require.Equal(t, results[0].Results[0].ID, r.Results[0].ID)
		if r.Replayed {
			replayed++
		}
	}
	require.Equal(t, requests-1, replayed)
	var used, draws, operations int64
	require.NoError(t, db.QueryRow(`SELECT used_chances FROM lottery_accounts WHERE user_id=2`).Scan(&used))
	require.Equal(t, int64(1), used)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_draws`).Scan(&draws))
	require.Equal(t, int64(1), draws)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_operations`).Scan(&operations))
	require.Equal(t, int64(1), operations)
	cfg, err = s.Config(ctx)
	require.NoError(t, err)
	cfg.Enabled = false
	_, err = s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	got, err := s.Draw(ctx, 2, "permanent", 1)
	require.NoError(t, err)
	require.True(t, got.Replayed)
	require.Equal(t, results[0].ID, got.ID)
	_, err = s.Draw(ctx, 2, "permanent", 10)
	require.Equal(t, 409, app.Code(err))
	_, err = s.Draw(ctx, 2, "new-after-pause", 1)
	require.Equal(t, 403, app.Code(err))
}

func TestPostgresCustomManualFulfillmentDoesNotAutoGrantMoney(t *testing.T) {
	s, db := postgresService(t)
	ctx := context.Background()
	cfg, err := s.Config(ctx)
	require.NoError(t, err)
	cfg.Enabled = true
	cfg.Prizes = []Prize{{ID: "custom", Name: "手工大奖", Type: PrizeCustom, Description: "人工联系领奖", Probability: 100, Enabled: true}}
	_, err = s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO lottery_accounts(user_id,granted_chances) VALUES(2,1)`)
	require.NoError(t, err)
	batch, err := s.Draw(ctx, 2, "custom", 1)
	require.NoError(t, err)
	r := batch.Results[0]
	require.Equal(t, "pending", r.Status)
	rewards := s.rewards.(*testRewards)
	require.Zero(t, rewards.calls)
	fulfilled, err := s.Fulfill(ctx, 1, r.ID, "confirm")
	require.NoError(t, err)
	require.Equal(t, "fulfilled", fulfilled.Status)
	_, err = s.Fulfill(ctx, 1, r.ID, "confirm-again")
	require.NoError(t, err)
	require.Zero(t, rewards.calls)
	var balance float64
	var actor int64
	require.NoError(t, db.QueryRow(`SELECT balance FROM users WHERE id=2`).Scan(&balance))
	require.Equal(t, -10.0, balance)
	require.NoError(t, db.QueryRow(`SELECT fulfilled_by FROM lottery_draws WHERE id=$1`, r.ID).Scan(&actor))
	require.Equal(t, int64(1), actor)
}

func TestPostgresAutoRewardFailureKeepsResultAndRetryClaimsOnlyOnce(t *testing.T) {
	s, db := postgresService(t)
	ctx := context.Background()
	stock := int64(1)
	cfg, err := s.Config(ctx)
	require.NoError(t, err)
	cfg.Enabled = true
	cfg.Prizes = []Prize{{ID: "balance", Name: "余额奖", Type: PrizeBalance, Amount: 1, Probability: 100, Stock: &stock, Enabled: true}}
	_, err = s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO lottery_accounts(user_id,granted_chances) VALUES(2,1)`)
	require.NoError(t, err)
	rewards := s.rewards.(*testRewards)
	rewards.grantErr = errors.New("temporary grant failure")
	batch, err := s.Draw(ctx, 2, "pending", 1)
	require.NoError(t, err)
	record := batch.Results[0]
	require.Equal(t, "pending", record.Status)
	require.True(t, record.Won)
	require.NotEmpty(t, record.Error)
	var balance float64
	var awarded, used int64
	require.NoError(t, db.QueryRow(`SELECT balance FROM users WHERE id=2`).Scan(&balance))
	require.Equal(t, -10.0, balance)
	require.NoError(t, db.QueryRow(`SELECT awarded FROM lottery_prize_inventory WHERE prize_id='balance'`).Scan(&awarded))
	require.Equal(t, int64(1), awarded)
	require.NoError(t, db.QueryRow(`SELECT used_chances FROM lottery_accounts WHERE user_id=2`).Scan(&used))
	require.Equal(t, int64(1), used)
	rewards.grantErr = nil
	got, err := s.Fulfill(ctx, 1, record.ID, "retry-original")
	require.NoError(t, err)
	require.Equal(t, "fulfilled", got.Status)
	require.Empty(t, got.Error)
	_, err = s.Fulfill(ctx, 1, record.ID, "other-retry")
	require.NoError(t, err)
	require.NoError(t, db.QueryRow(`SELECT balance FROM users WHERE id=2`).Scan(&balance))
	require.Equal(t, -9.0, balance)
	replay, err := s.Draw(ctx, 2, "pending", 1)
	require.NoError(t, err)
	require.True(t, replay.Replayed)
	require.Equal(t, record.ID, replay.Results[0].ID)
	require.Equal(t, "fulfilled", replay.Results[0].Status)
}
