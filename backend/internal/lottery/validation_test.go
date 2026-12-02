package lottery

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func mustDecimal(t *testing.T, value string) decimal.Decimal {
	t.Helper()
	v, err := decimal.NewFromString(value)
	require.NoError(t, err)
	return v
}

func TestValidateFivePrizeTypesAndDisplayOnly(t *testing.T) {
	group := int64(1)
	for _, p := range []Prize{{ID: "b", Name: "余额", Type: PrizeBalance, Amount: .2}, {ID: "s", Name: "订阅", Type: PrizeSubscription, GroupID: &group, Days: 7}, {ID: "f", Name: "碎片", Type: PrizeFragment, FragmentCount: 2}, {ID: "c", Name: "大奖", Type: PrizeCustom, Description: "人工联系发放"}, {ID: "n", Name: "未中奖", Type: PrizeNone}} {
		require.NoError(t, validatePrize(p))
		p.DisplayOnly = true
		if p.Type == PrizeNone {
			require.Error(t, validatePrize(p))
			continue
		}
		require.NoError(t, validatePrize(p))
		p.Probability = .01
		require.Error(t, validatePrize(p))
	}
	for _, value := range []float64{math.NaN(), math.Inf(1), 0, -1, .000000001} {
		require.Error(t, validatePrize(Prize{ID: "b", Name: "余额", Type: PrizeBalance, Amount: value}))
	}
}

func TestProbabilitySelectionExcludesDisabledAndDisplayOnly(t *testing.T) {
	prizes := []Prize{{ID: "display", Type: PrizeCustom, DisplayOnly: true, Enabled: true, Probability: 100}, {ID: "disabled", Enabled: false, Probability: 100}, {ID: "balance", Type: PrizeBalance, Enabled: true, Probability: 20}, {ID: "none", Type: PrizeNone, Enabled: true, Probability: 80}}
	for _, test := range []struct {
		roll int
		id   string
	}{{0, "balance"}, {1999, "balance"}, {2000, "none"}, {9999, "none"}} {
		p, err := selectPrize(prizes, test.roll)
		require.NoError(t, err)
		require.Equal(t, test.id, p.ID)
	}
	_, err := selectPrize(prizes, 10000)
	require.Error(t, err)
}

func TestPublicDTOsDoNotLeakProbabilityOrAccounts(t *testing.T) {
	raw, err := json.Marshal(PublicPrize{PrizeSnapshot: snapshot(Prize{ID: "display", Type: PrizeCustom, Name: "大奖", Probability: 10, DisplayOnly: true})})
	require.NoError(t, err)
	require.NotContains(t, string(raw), "probability")
	require.NotContains(t, string(raw), "display_only")
	raw, err = json.Marshal(Winner{ID: 1, MaskedAccount: maskAccount("用户@example.com"), PrizeName: "大奖"})
	require.NoError(t, err)
	require.NotContains(t, string(raw), "user_id")
	require.NotContains(t, string(raw), "用户@example.com")
}

func TestConfigRejectsBadSumAndAmounts(t *testing.T) {
	cfg := testConfig(Prize{ID: "none", Name: "谢谢参与", Type: PrizeNone, Probability: 100, Enabled: true})
	require.NoError(t, validateConfig(cfg))
	cfg.Prizes[0].Probability = 99
	require.Error(t, validateConfig(cfg))
	cfg.Prizes[0].Probability = 100
	cfg.ThresholdCNY = math.NaN()
	require.Error(t, validateConfig(cfg))
	cfg.ThresholdCNY = 50
	cfg.FragmentRule.Balance = .00000001
	require.NoError(t, validateConfig(cfg))
	cfg.FragmentRule.Balance = .000000001
	require.Error(t, validateConfig(cfg))
	require.Error(t, validatePrize(Prize{ID: "c", Name: "奖品", Type: PrizeCustom, Description: strings.Repeat("奖", 501)}))
}
