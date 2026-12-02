package lottery

import (
	"encoding/json"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestHiddenPrizeParticipatesInProbabilityAndSelection(t *testing.T) {
	hidden := Prize{ID: "hidden", Name: "隐藏余额奖", Type: PrizeBalance, Amount: 1, Probability: 100, Enabled: true, HideFromPool: true}
	require.NoError(t, validateConfig(testConfig(hidden)))
	for _, roll := range []int{0, 5000, 9999} {
		prize, err := selectPrize([]Prize{hidden}, roll)
		require.NoError(t, err)
		require.Equal(t, hidden.ID, prize.ID)
	}
	hidden.DisplayOnly, hidden.Probability = true, 0
	require.ErrorContains(t, validatePrize(hidden), "不能同时隐藏")
}

func TestPublicPrizesPreserveSavedOrderAndFilterOnlyHiddenOrDisabled(t *testing.T) {
	svc, mock, _ := testService(t)
	cfg := testConfig(Prize{})
	cfg.Prizes = []Prize{
		Prize{ID: "z-last-alphabetically", Enabled: true},
		Prize{ID: "hidden", Enabled: true, HideFromPool: true},
		Prize{ID: "a-first-alphabetically", Enabled: true},
		Prize{ID: "disabled"},
		Prize{ID: "display", Enabled: true, DisplayOnly: true},
	}
	mock.ExpectQuery(`SELECT prize_id,stock,awarded FROM lottery_prize_inventory`).
		WillReturnRows(sqlmock.NewRows([]string{"prize_id", "stock", "awarded"}))
	public, err := svc.publicConfig(t.Context(), cfg)
	require.NoError(t, err)
	ids := make([]string, 0, len(public.Prizes))
	for _, prize := range public.Prizes {
		ids = append(ids, prize.ID)
	}
	require.Equal(t, []string{"z-last-alphabetically", "a-first-alphabetically", "display"}, ids)
	raw, err := json.Marshal(public)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "hide_from_pool")
	require.NotContains(t, string(raw), "display_only")
	require.NotContains(t, string(raw), "probability")
}

func TestLegacyPrizeRemainsVisibleWithoutVisibilityField(t *testing.T) {
	var prize Prize
	require.NoError(t, json.Unmarshal([]byte(`{"id":"legacy","name":"旧奖品","type":"none","enabled":true,"probability":100}`), &prize))
	require.False(t, prize.HideFromPool)
	require.NoError(t, validatePrize(prize))
}
