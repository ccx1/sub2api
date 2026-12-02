package lottery

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func guaranteePostgresService(t *testing.T, mode string, threshold int, stock *int64) (*Service, *sql.DB) {
	t.Helper()
	s, db := postgresService(t)
	ddl, err := migrations.FS.ReadFile("324_lottery_guarantee.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(ddl))
	require.NoError(t, err)
	cfg, err := s.Config(t.Context())
	require.NoError(t, err)
	cfg.Enabled = true
	cfg.Prizes = []Prize{
		{ID: "guaranteed", Name: "保底余额奖", Type: PrizeBalance, Amount: 1, Stock: stock, Enabled: true},
		{ID: "none", Name: "谢谢参与", Type: PrizeNone, Probability: 100, Enabled: true},
	}
	input := guaranteeTestConfig(t, *cfg, true, mode, threshold)
	_, err = s.SaveConfig(t.Context(), 1, input)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO lottery_accounts(user_id,granted_chances) VALUES(2,100)`)
	require.NoError(t, err)
	return s, db
}

func guaranteeTestConfig(t *testing.T, cfg Config, enabled bool, mode string, threshold int) Config {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"guarantee": map[string]any{
		"enabled": enabled, "mode": mode, "threshold": threshold, "prize_ids": []string{"guaranteed"},
	}})
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &cfg))
	return cfg
}

func guaranteeTestMode(t *testing.T, prize PrizeSnapshot) string {
	t.Helper()
	raw, err := json.Marshal(prize)
	require.NoError(t, err)
	var fields map[string]any
	require.NoError(t, json.Unmarshal(raw, &fields))
	mode, _ := fields["guarantee_mode"].(string)
	return mode
}

func guaranteeTestDraw(t *testing.T, s *Service, key string, count int) *DrawBatch {
	t.Helper()
	batch, err := s.Draw(t.Context(), 2, key, count)
	require.NoError(t, err)
	require.Len(t, batch.Results, count)
	require.Equal(t, count, batch.Count)
	return batch
}

func TestPostgresLotteryGuaranteeIntervalTenDrawAndPermanentReplay(t *testing.T) {
	s, db := guaranteePostgresService(t, "interval", 3, nil)
	guaranteeTestDraw(t, s, "first", 1)
	batch := guaranteeTestDraw(t, s, "ten", 10)
	for i, record := range batch.Results {
		if (i+2)%3 == 0 {
			require.Equal(t, "guaranteed", record.Prize.ID)
			require.Equal(t, "interval", guaranteeTestMode(t, record.Prize))
			require.Equal(t, "fulfilled", record.Status)
		} else {
			require.Equal(t, "none", record.Prize.ID)
			require.Empty(t, guaranteeTestMode(t, record.Prize))
		}
	}
	require.Equal(t, int64(11), batch.Account.UsedChances)
	replay := guaranteeTestDraw(t, s, "ten", 10)
	require.True(t, replay.Replayed)
	require.Equal(t, batch.ID, replay.ID)
	require.Equal(t, batch.Results, replay.Results)
	last := guaranteeTestDraw(t, s, "twelfth", 1)
	require.Equal(t, "interval", guaranteeTestMode(t, last.Results[0].Prize))
	var used, draws, awarded int64
	var balance float64
	require.NoError(t, db.QueryRow(`SELECT used_chances FROM lottery_accounts WHERE user_id=2`).Scan(&used))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_draws`).Scan(&draws))
	require.NoError(t, db.QueryRow(`SELECT awarded FROM lottery_prize_inventory WHERE prize_id='guaranteed'`).Scan(&awarded))
	require.NoError(t, db.QueryRow(`SELECT balance FROM users WHERE id=2`).Scan(&balance))
	require.Equal(t, int64(12), used)
	require.Equal(t, int64(12), draws)
	require.Equal(t, int64(4), awarded)
	require.Equal(t, -6.0, balance)
}

func TestPostgresLotteryGuaranteeMissNormalWinResetsProgress(t *testing.T) {
	s, _ := guaranteePostgresService(t, "miss", 3, nil)
	cfg, err := s.Config(t.Context())
	require.NoError(t, err)
	cfg.Prizes[0].Probability, cfg.Prizes[1].Probability = 20, 80
	_, err = s.SaveConfig(t.Context(), 1, *cfg)
	require.NoError(t, err)
	for i, roll := range []int{9999, 0, 9999, 9999, 9999, 9999, 9999, 9999} {
		s.random = func() (int, error) { return roll, nil }
		batch := guaranteeTestDraw(t, s, fmt.Sprintf("miss-%d", i), 1)
		record := batch.Results[0]
		if i == 4 || i == 7 {
			require.Equal(t, "guaranteed", record.Prize.ID)
			require.Equal(t, "miss", guaranteeTestMode(t, record.Prize))
		} else if i == 1 {
			require.Equal(t, "guaranteed", record.Prize.ID)
			require.Empty(t, guaranteeTestMode(t, record.Prize))
		} else {
			require.Equal(t, "none", record.Prize.ID)
		}
	}
}

func TestPostgresLotteryGuaranteePausePreservesAndRuleChangeResets(t *testing.T) {
	s, _ := guaranteePostgresService(t, "interval", 3, nil)
	guaranteeTestDraw(t, s, "one", 1)
	guaranteeTestDraw(t, s, "two", 1)
	cfg, err := s.Config(t.Context())
	require.NoError(t, err)
	input := guaranteeTestConfig(t, *cfg, false, "interval", 3)
	_, err = s.SaveConfig(t.Context(), 1, input)
	require.NoError(t, err)
	paused := guaranteeTestDraw(t, s, "paused", 1)
	require.Equal(t, "none", paused.Results[0].Prize.ID)
	cfg, err = s.Config(t.Context())
	require.NoError(t, err)
	input = guaranteeTestConfig(t, *cfg, true, "interval", 3)
	_, err = s.SaveConfig(t.Context(), 1, input)
	require.NoError(t, err)
	resumed := guaranteeTestDraw(t, s, "resumed", 1)
	require.Equal(t, "interval", guaranteeTestMode(t, resumed.Results[0].Prize))
	guaranteeTestDraw(t, s, "before-change-one", 1)
	guaranteeTestDraw(t, s, "before-change-two", 1)
	cfg, err = s.Config(t.Context())
	require.NoError(t, err)
	input = guaranteeTestConfig(t, *cfg, true, "interval", 4)
	_, err = s.SaveConfig(t.Context(), 1, input)
	require.NoError(t, err)
	for i := 0; i < 4; i++ {
		batch := guaranteeTestDraw(t, s, fmt.Sprintf("changed-%d", i), 1)
		if i < 3 {
			require.Equal(t, "none", batch.Results[0].Prize.ID)
		} else {
			require.Equal(t, "interval", guaranteeTestMode(t, batch.Results[0].Prize))
		}
	}
}

func TestPostgresLotteryGuaranteeConcurrentKeysAdvanceOncePerDraw(t *testing.T) {
	s, db := guaranteePostgresService(t, "interval", 2, nil)
	guaranteeTestDraw(t, s, "initial", 1)
	var wg sync.WaitGroup
	results, failures := make([]*DrawBatch, 2), make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], failures[i] = s.Draw(context.Background(), 2, fmt.Sprintf("concurrent-%d", i), 1)
		}(i)
	}
	wg.Wait()
	wins := 0
	for i, batch := range results {
		require.NoError(t, failures[i])
		if batch.Results[0].Won {
			wins++
			require.Equal(t, "interval", guaranteeTestMode(t, batch.Results[0].Prize))
		}
	}
	require.Equal(t, 1, wins)
	var used, draws int64
	require.NoError(t, db.QueryRow(`SELECT used_chances FROM lottery_accounts WHERE user_id=2`).Scan(&used))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_draws`).Scan(&draws))
	require.Equal(t, int64(3), used)
	require.Equal(t, int64(3), draws)
	batch := guaranteeTestDraw(t, s, "after-concurrent", 1)
	require.Equal(t, "interval", guaranteeTestMode(t, batch.Results[0].Prize))
}

func TestPostgresLotteryGuaranteeEmptyStockRollsBackBatchAndOriginalKeyRetries(t *testing.T) {
	stock := int64(1)
	s, db := guaranteePostgresService(t, "interval", 3, &stock)
	_, err := s.Draw(t.Context(), 2, "restock-retry", 10)
	require.Error(t, err)
	var used, awarded, draws, operations int64
	require.NoError(t, db.QueryRow(`SELECT used_chances FROM lottery_accounts WHERE user_id=2`).Scan(&used))
	require.NoError(t, db.QueryRow(`SELECT awarded FROM lottery_prize_inventory WHERE prize_id='guaranteed'`).Scan(&awarded))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_draws`).Scan(&draws))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_operations WHERE kind='draw'`).Scan(&operations))
	require.Zero(t, used)
	require.Zero(t, awarded)
	require.Zero(t, draws)
	require.Zero(t, operations)
	cfg, err := s.Config(t.Context())
	require.NoError(t, err)
	stock = 3
	cfg.Prizes[0].Stock = &stock
	_, err = s.SaveConfig(t.Context(), 1, *cfg)
	require.NoError(t, err)
	batch := guaranteeTestDraw(t, s, "restock-retry", 10)
	require.False(t, batch.Replayed)
	require.Equal(t, int64(10), batch.Account.UsedChances)
	wins := 0
	for _, record := range batch.Results {
		if record.Won {
			wins++
			require.Equal(t, "interval", guaranteeTestMode(t, record.Prize))
		}
	}
	require.Equal(t, 3, wins)
}

func TestPostgresLotteryGuaranteeCandidatesReorderAndReturningRuleRevision(t *testing.T) {
	s, _ := guaranteePostgresService(t, "interval", 3, nil)
	cfg, err := s.Config(t.Context())
	require.NoError(t, err)
	zero := int64(0)
	cfg.Prizes = append(cfg.Prizes, Prize{ID: "empty", Name: "已发完", Type: PrizeBalance, Amount: 2, Stock: &zero, Enabled: true})
	require.NoError(t, json.Unmarshal([]byte(`{"guarantee":{"prize_ids":["guaranteed","empty"]}}`), cfg))
	_, err = s.SaveConfig(t.Context(), 1, *cfg)
	require.NoError(t, err)
	guaranteeTestDraw(t, s, "before-reorder-one", 1)
	guaranteeTestDraw(t, s, "before-reorder-two", 1)
	cfg, err = s.Config(t.Context())
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(`{"guarantee":{"prize_ids":["empty","guaranteed"]}}`), cfg))
	_, err = s.SaveConfig(t.Context(), 1, *cfg)
	require.NoError(t, err)
	batch := guaranteeTestDraw(t, s, "after-reorder", 1)
	require.Equal(t, "guaranteed", batch.Results[0].Prize.ID)
	require.Equal(t, "interval", guaranteeTestMode(t, batch.Results[0].Prize))
	guaranteeTestDraw(t, s, "before-temporary-rule", 1)
	for _, threshold := range []int{4, 3} {
		cfg, err = s.Config(t.Context())
		require.NoError(t, err)
		raw, marshalErr := json.Marshal(map[string]any{"guarantee": map[string]int{"threshold": threshold}})
		require.NoError(t, marshalErr)
		require.NoError(t, json.Unmarshal(raw, cfg))
		_, err = s.SaveConfig(t.Context(), 1, *cfg)
		require.NoError(t, err)
	}
	for i := 0; i < 3; i++ {
		batch = guaranteeTestDraw(t, s, fmt.Sprintf("returned-rule-%d", i), 1)
		if i < 2 {
			require.Equal(t, "none", batch.Results[0].Prize.ID)
		} else {
			require.Equal(t, "interval", guaranteeTestMode(t, batch.Results[0].Prize))
		}
	}
}
