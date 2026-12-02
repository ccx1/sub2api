package lottery

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func guaranteeConfigForTest() Config {
	cfg := testConfig(Prize{ID: "none", Name: "谢谢参与", Type: PrizeNone, Probability: 100, Enabled: true})
	cfg.Prizes = append(cfg.Prizes, Prize{ID: "gift", Name: "保底奖", Type: PrizeBalance, Amount: 1, Enabled: true, HideFromPool: true})
	cfg.Guarantee = GuaranteeConfig{Enabled: true, Mode: GuaranteeInterval, Threshold: 3, PrizeIDs: []string{"gift"}}
	return cfg
}

func TestLotteryGuaranteeConfigValidation(t *testing.T) {
	require.NoError(t, validateConfig(guaranteeConfigForTest()))
	for _, tc := range []struct {
		name string
		edit func(*Config)
	}{
		{"mode", func(c *Config) { c.Guarantee.Mode = "unknown" }},
		{"zero", func(c *Config) { c.Guarantee.Threshold = 0 }},
		{"too-large", func(c *Config) { c.Guarantee.Threshold = 1000001 }},
		{"empty", func(c *Config) { c.Guarantee.PrizeIDs = nil }},
		{"duplicate", func(c *Config) { c.Guarantee.PrizeIDs = []string{"gift", "gift"} }},
		{"missing", func(c *Config) { c.Guarantee.PrizeIDs = []string{"missing"} }},
		{"none", func(c *Config) { c.Guarantee.PrizeIDs = []string{"none"} }},
		{"disabled", func(c *Config) { c.Prizes[1].Enabled = false }},
		{"display-only", func(c *Config) { c.Prizes[1].DisplayOnly = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := guaranteeConfigForTest()
			tc.edit(&cfg)
			require.Error(t, validateConfig(cfg))
			cfg.Guarantee.Enabled = false
			require.NoError(t, validateGuarantee(cfg), "停用规则允许保留草稿")
		})
	}
}

func TestLotteryGuaranteeRevisionCannotResurrectOldProgress(t *testing.T) {
	old := guaranteeConfigForTest().Guarantee
	old.Revision = 4
	input := old
	input.Threshold = 10
	input.Revision = 900
	reconcileGuarantee(&input, old)
	require.Equal(t, int64(5), input.Revision)
	reverted := old
	reconcileGuarantee(&reverted, input)
	require.Equal(t, int64(6), reverted.Revision)
	require.NotEqual(t, guaranteeKey(old), guaranteeKey(reverted))
	paused := reverted
	paused.Enabled = false
	reconcileGuarantee(&paused, reverted)
	require.Equal(t, guaranteeKey(reverted), guaranteeKey(paused))
	ordered := old
	ordered.PrizeIDs = []string{"gift", "other"}
	reversed := ordered
	reversed.PrizeIDs = []string{"other", "gift"}
	require.Equal(t, guaranteeKey(ordered), guaranteeKey(reversed))
}

func TestLotteryGuaranteeMissCountsExhaustedFallbackAsMiss(t *testing.T) {
	cfg := GuaranteeConfig{Enabled: true, Mode: GuaranteeMiss, Threshold: 3, PrizeIDs: []string{"stock-exhausted"}}
	progress := guaranteeProgress{Count: 1}
	progress.advance(cfg, DrawRecord{Prize: PrizeSnapshot{ID: "stock-exhausted", Type: PrizeNone}})
	require.Equal(t, int64(2), progress.Count)
	progress.advance(cfg, DrawRecord{Won: true, Prize: PrizeSnapshot{ID: "stock-exhausted", Type: PrizeBalance}})
	require.Zero(t, progress.Count)
	cfg.Mode = GuaranteeInterval
	progress.Count = 1
	progress.advance(cfg, DrawRecord{Won: true, Prize: PrizeSnapshot{ID: "stock-exhausted", Type: PrizeBalance}})
	require.Equal(t, int64(2), progress.Count, "循环保底不会因提前中奖而重置")
}

func TestLotteryGuaranteeSelectsOnlyAvailablePoolAndIgnoresOrdinaryOdds(t *testing.T) {
	s, mock, _ := testService(t)
	cfg := guaranteeConfigForTest()
	cfg.Guarantee.PrizeIDs = append(cfg.Guarantee.PrizeIDs, "sold-out")
	cfg.Prizes = append(cfg.Prizes, Prize{ID: "sold-out", Name: "已售完", Type: PrizeBalance, Amount: 2, Enabled: true})
	mock.ExpectQuery(`SELECT prize_id FROM lottery_prize_inventory`).WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"prize_id"}).AddRow("gift"))
	mock.ExpectExec(`UPDATE lottery_prize_inventory`).WithArgs("gift").WillReturnResult(sqlmock.NewResult(0, 1))
	p, mode, err := s.drawPrize(context.Background(), cfg, &guaranteeProgress{Count: 2})
	require.NoError(t, err)
	require.Equal(t, "gift", p.ID)
	require.Equal(t, GuaranteeInterval, mode)
	require.Zero(t, p.Probability)
	require.True(t, p.HideFromPool)
}

func TestLotteryGuaranteeUniformSelectionRejectsTailAndPropagatesRandomFailure(t *testing.T) {
	s, _, _ := testService(t)
	rolls := []int{9999, 2}
	s.random = func() (int, error) {
		roll := rolls[0]
		rolls = rolls[1:]
		return roll, nil
	}
	index, err := s.uniformPrizeIndex(3)
	require.NoError(t, err)
	require.Equal(t, 2, index)
	require.Empty(t, rolls)
	s.random = func() (int, error) { return 0, errors.New("random failed") }
	_, err = s.uniformPrizeIndex(3)
	require.ErrorContains(t, err, "random failed")
	s.random = func() (int, error) { return 10000, nil }
	_, err = s.uniformPrizeIndex(3)
	require.ErrorContains(t, err, "随机数无效")
}
