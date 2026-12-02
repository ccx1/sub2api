package lottery

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"math"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func displayProbability(value float64) *float64 { return &value }

func TestLotteryDisplayProbabilityAcceptsZeroAndIndependentTotals(t *testing.T) {
	for _, value := range []float64{0, .01, 12.34, 100} {
		t.Run(fmt.Sprint(value), func(t *testing.T) {
			prize := Prize{ID: "cash", Name: "余额", Type: PrizeBalance, Amount: 1, Probability: 100, DisplayProbability: &value, Enabled: true}
			require.NoError(t, validateConfig(testConfig(prize)))
		})
	}
	cfg := testConfig(Prize{})
	cfg.Prizes = []Prize{
		{ID: "first", Name: "奖项一", Type: PrizeBalance, Amount: 1, Probability: 20, DisplayProbability: displayProbability(90), Enabled: true},
		{ID: "second", Name: "奖项二", Type: PrizeBalance, Amount: 1, Probability: 80, DisplayProbability: displayProbability(75), Enabled: true},
	}
	require.NoError(t, validateConfig(cfg), "展示概率不参与实际概率合计校验")
}

func TestLotteryDisplayProbabilityRejectsInvalidValues(t *testing.T) {
	for _, value := range []float64{-.01, 100.01, .001, math.NaN(), math.Inf(1), math.Inf(-1)} {
		t.Run(fmt.Sprint(value), func(t *testing.T) {
			prize := Prize{ID: "cash", Name: "余额", Type: PrizeBalance, Amount: 1, Probability: 100, DisplayProbability: &value, Enabled: true}
			require.Error(t, validatePrize(prize))
		})
	}
}

func TestLotteryDisplayProbabilityNeverChangesActualDrawSelection(t *testing.T) {
	prizes := []Prize{
		{ID: "actual-winner", Name: "实际中奖", Type: PrizeBalance, Amount: 1, Probability: 100, DisplayProbability: displayProbability(0), Enabled: true},
		{ID: "display-winner", Name: "展示概率", Type: PrizeBalance, Amount: 1, Probability: 0, DisplayProbability: displayProbability(100), Enabled: true},
	}
	for _, roll := range []int{0, 1, 5000, 9999} {
		selected, err := selectPrize(prizes, roll)
		require.NoError(t, err)
		require.Equal(t, "actual-winner", selected.ID)
	}
	prize := cleanPrize(Prize{ID: "display-only", Name: "仅展示", Type: PrizeCustom, Description: "人工奖品", Probability: 0, DisplayProbability: displayProbability(42.25), DisplayOnly: true, Enabled: true})
	require.NoError(t, validatePrize(prize))
	require.Equal(t, 42.25, *prize.DisplayProbability)
	require.Zero(t, prize.Probability)
	raw, err := json.Marshal(snapshot(prize))
	require.NoError(t, err)
	var snapshotFields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &snapshotFields))
	require.NotContains(t, snapshotFields, "probability")
	require.NotContains(t, snapshotFields, "display_probability")
}

type displayProbabilityConfigJSON struct{}

func (displayProbabilityConfigJSON) Match(value driver.Value) bool {
	raw, ok := value.(string)
	if !ok {
		return false
	}
	var cfg struct {
		Prizes []struct {
			ID                 string   `json:"id"`
			Probability        *float64 `json:"probability"`
			DisplayProbability *float64 `json:"display_probability"`
		} `json:"prizes"`
	}
	if json.Unmarshal([]byte(raw), &cfg) != nil || len(cfg.Prizes) != 2 {
		return false
	}
	first, second := cfg.Prizes[0], cfg.Prizes[1]
	return first.ID == "first" && first.Probability != nil && *first.Probability == 20 &&
		first.DisplayProbability != nil && *first.DisplayProbability == 90 &&
		second.ID == "second" && second.Probability != nil && *second.Probability == 80 &&
		second.DisplayProbability != nil && *second.DisplayProbability == 75
}

func TestLotteryDisplayProbabilityAdminSaveAndReadRoundTrip(t *testing.T) {
	svc, mock, _ := testService(t)
	old := testConfig(Prize{ID: "none", Name: "未中奖", Type: PrizeNone, Probability: 100, Enabled: true})
	old.Enabled = false
	input := old
	input.Prizes = []Prize{
		{ID: "first", Name: "奖项一", Type: PrizeBalance, Amount: 1, Probability: 20, DisplayProbability: displayProbability(90), Enabled: true},
		{ID: "second", Name: "奖项二", Type: PrizeBalance, Amount: 1, Probability: 80, DisplayProbability: displayProbability(75), Enabled: true},
	}
	mock.ExpectBegin()
	expectUser(mock, 1, false)
	expectConfig(mock, old, true)
	expectFragmentConfigSave(mock)
	for _, id := range []string{"first", "second"} {
		mock.ExpectExec(`INSERT INTO lottery_prize_inventory`).WithArgs(id, nil).WillReturnResult(sqlmock.NewResult(0, 1))
	}
	mock.ExpectExec(`UPDATE lottery_config SET version`).WithArgs(int64(2), displayProbabilityConfigJSON{}, int64(1)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO lottery_config_history`).WithArgs(int64(2), displayProbabilityConfigJSON{}, int64(1)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	saved, err := svc.SaveConfig(t.Context(), 1, input)
	require.NoError(t, err)
	expectConfig(mock, *saved, false)
	loaded, err := svc.Config(t.Context())
	require.NoError(t, err)
	require.Equal(t, 20.0, loaded.Prizes[0].Probability)
	require.Equal(t, 90.0, *loaded.Prizes[0].DisplayProbability)
	require.Equal(t, 80.0, loaded.Prizes[1].Probability)
	require.Equal(t, 75.0, *loaded.Prizes[1].DisplayProbability)
}

func TestLotteryDisplayProbabilityPublicConfigOmitsActualAndLegacyUnset(t *testing.T) {
	svc, mock, _ := testService(t)
	cfg := testConfig(Prize{})
	cfg.Prizes = []Prize{
		{ID: "legacy", Name: "未设置展示概率", Probability: 99, Enabled: true},
		{ID: "zero", Name: "显式零", Probability: 1, DisplayProbability: displayProbability(0), Enabled: true},
		{ID: "display", Name: "仅展示", Probability: 0, DisplayProbability: displayProbability(42.25), DisplayOnly: true, Enabled: true},
		{ID: "hidden", DisplayProbability: displayProbability(100), Enabled: true, HideFromPool: true},
		{ID: "disabled", DisplayProbability: displayProbability(100)},
	}
	mock.ExpectQuery(`SELECT prize_id,stock,awarded FROM lottery_prize_inventory`).
		WillReturnRows(sqlmock.NewRows([]string{"prize_id", "stock", "awarded"}))
	public, err := svc.publicConfig(t.Context(), cfg)
	require.NoError(t, err)
	raw, err := json.Marshal(public)
	require.NoError(t, err)
	var payload struct {
		Prizes []map[string]json.RawMessage `json:"prizes"`
	}
	require.NoError(t, json.Unmarshal(raw, &payload))
	require.Len(t, payload.Prizes, 3)
	for _, prize := range payload.Prizes {
		require.NotContains(t, prize, "probability")
		require.NotContains(t, prize, "display_only")
		require.NotContains(t, prize, "hide_from_pool")
	}
	require.NotContains(t, payload.Prizes[0], "display_probability")
	require.Equal(t, "0", string(payload.Prizes[1]["display_probability"]))
	require.Equal(t, "42.25", string(payload.Prizes[2]["display_probability"]))
}
