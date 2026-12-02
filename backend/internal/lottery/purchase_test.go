package lottery

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	app "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func purchaseConfig() Config {
	cfg := testConfig(Prize{ID: "none", Name: "谢谢参与", Type: PrizeNone, Probability: 100, Enabled: true})
	cfg.BalancePurchase = BalancePurchaseConfig{Enabled: true, UnitPrice: .25}
	return cfg
}

func TestLotteryPurchaseRejectsInvalidRequestBeforeTransaction(t *testing.T) {
	for _, input := range []PurchaseRequest{
		{Count: 0, ConfigVersion: 1}, {Count: -1, ConfigVersion: 1},
		{Count: 10001, ConfigVersion: 1},
		{Count: 1, ConfigVersion: 0}, {Count: 1, ConfigVersion: -1},
	} {
		t.Run(fmt.Sprint(input), func(t *testing.T) {
			s, _, rewards := testService(t)
			_, err := s.PurchaseChances(context.Background(), 2, "invalid", input)
			require.Equal(t, 400, app.Code(err))
			require.Zero(t, rewards.after)
		})
	}
}

func TestLotteryPurchaseConfigValidatesPositivePrecisePrice(t *testing.T) {
	for _, price := range []float64{0, -1, 1e8 + 1, .000000001, math.NaN(), math.Inf(1)} {
		t.Run(fmt.Sprint(price), func(t *testing.T) {
			cfg := purchaseConfig()
			cfg.BalancePurchase.UnitPrice = price
			require.Error(t, validateConfig(cfg))
		})
	}
	for _, price := range []float64{.00000001, .25, 1e8} {
		cfg := purchaseConfig()
		cfg.BalancePurchase.UnitPrice = price
		require.NoError(t, validateConfig(cfg))
	}
	cfg := purchaseConfig()
	cfg.BalancePurchase = BalancePurchaseConfig{}
	require.NoError(t, validateConfig(cfg), "旧配置不包含兑换设置时保持兼容")
}

func TestLotteryPurchaseDynamicOptionsValidateIndependentPrices(t *testing.T) {
	cfg := purchaseConfig()
	cfg.BalancePurchase.UnitPrice = 0
	cfg.BalancePurchase.Options = []BalancePurchaseOption{{ID: "three", Count: 3, Cost: .7}, {ID: "three-discount", Count: 3, Cost: .6}}
	require.NoError(t, validateConfig(cfg))
	for _, option := range []BalancePurchaseOption{
		{ID: "", Count: 3, Cost: 1}, {ID: "custom", Count: 0, Cost: 1},
		{ID: "custom", Count: 10001, Cost: 1}, {ID: "custom", Count: 3, Cost: 0},
		{ID: "custom", Count: 3, Cost: -1}, {ID: "custom", Count: 3, Cost: .000000001},
		{ID: "custom", Count: 3, Cost: math.NaN()}, {ID: "custom", Count: 3, Cost: math.Inf(1)},
		{ID: "custom", Count: 3, Cost: 1e10 + 1},
	} {
		cfg.BalancePurchase.Options = []BalancePurchaseOption{option}
		err := validateConfig(cfg)
		require.Error(t, err, fmt.Sprint(option))
		if option.Cost > 1e10 {
			require.ErrorContains(t, err, "站内额度须为正数且不超过 10000000000")
		}
	}
	cfg.BalancePurchase.Options = []BalancePurchaseOption{{ID: "max", Count: 10000, Cost: 1e10}}
	require.NoError(t, validateConfig(cfg))
	cfg.BalancePurchase.Options = []BalancePurchaseOption{{ID: "same", Count: 3, Cost: 1}, {ID: "same", Count: 7, Cost: 2}}
	require.Error(t, validateConfig(cfg))
	cfg.BalancePurchase.Options = []BalancePurchaseOption{}
	require.Error(t, validateConfig(cfg), "启用后不能留下空档位")
	cfg.BalancePurchase.Enabled = false
	require.NoError(t, validateConfig(cfg), "显式删除全部档位后可关闭保存")
	cfg.BalancePurchase.Enabled = true
	for i := range 101 {
		cfg.BalancePurchase.Options = append(cfg.BalancePurchase.Options, BalancePurchaseOption{ID: fmt.Sprint(i), Count: i + 1, Cost: 1})
	}
	require.Error(t, validateConfig(cfg))
}

func TestLotteryPurchaseReplayPrecedesConfigAndBalanceChecks(t *testing.T) {
	s, mock, rewards := testService(t)
	input := PurchaseRequest{Count: 5, ConfigVersion: 1}
	original := ChancePurchase{ID: 8, Count: 5, UnitPrice: .25, Cost: 1.25, Balance: 3.75, ConfigVersion: 1, CreatedAt: testTime}
	mock.ExpectBegin()
	expectClaim(mock, "purchase", 2, "same", input, original)
	mock.ExpectCommit()
	got, err := s.PurchaseChances(context.Background(), 2, "same", input)
	require.NoError(t, err)
	require.True(t, got.Replayed)
	require.Equal(t, original.ID, got.ID)
	require.Equal(t, original.Cost, got.Cost)
	require.Zero(t, rewards.after)
}

func TestLotteryPurchaseRejectsInactiveOrStaleConfigBeforeDebit(t *testing.T) {
	for _, name := range []string{"disabled", "purchase-disabled", "not-started", "ended", "stale"} {
		t.Run(name, func(t *testing.T) {
			s, mock, rewards := testService(t)
			cfg := purchaseConfig()
			when := testTime.AddDate(0, 0, 1)
			switch name {
			case "disabled":
				cfg.Enabled = false
			case "purchase-disabled":
				cfg.BalancePurchase.Enabled = false
			case "not-started":
				cfg.StartsAt = &when
			case "ended":
				when = testTime
				cfg.EndsAt = &when
			case "stale":
				cfg.Version = 2
			}
			input := PurchaseRequest{Count: 1, ConfigVersion: 1}
			mock.ExpectBegin()
			expectClaim(mock, "purchase", 2, "rejected", input, nil)
			expectConfig(mock, cfg, true)
			mock.ExpectRollback()
			_, err := s.PurchaseChances(context.Background(), 2, "rejected", input)
			require.Error(t, err)
			require.Zero(t, rewards.after)
		})
	}
}

func TestLotteryPurchaseSameKeyChangedPayloadDoesNotTouchBalance(t *testing.T) {
	s, mock, rewards := testService(t)
	input := PurchaseRequest{Count: 10, ConfigVersion: 1}
	kh, _, err := operationHashes("same", input)
	require.NoError(t, err)
	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO lottery_operations`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT id,request_hash,result FROM lottery_operations`).WithArgs("purchase", int64(2), kh).
		WillReturnRows(sqlmock.NewRows([]string{"id", "request_hash", "result"}).AddRow("existing", "different-request", `{}`))
	mock.ExpectRollback()
	_, err = s.PurchaseChances(context.Background(), 2, "same", input)
	require.Equal(t, 409, app.Code(err))
	require.Zero(t, rewards.after)
}

func TestLotteryPurchaseInvalidIdempotencyKeyNeverDebits(t *testing.T) {
	for _, key := range []string{"", "invalid key", "中文"} {
		t.Run(key, func(t *testing.T) {
			s, mock, rewards := testService(t)
			mock.ExpectBegin()
			mock.ExpectRollback()
			_, err := s.PurchaseChances(context.Background(), 2, key, PurchaseRequest{Count: 1, ConfigVersion: 1})
			require.Equal(t, 400, app.Code(err))
			require.Zero(t, rewards.after)
		})
	}
}

func TestLotteryPurchaseCommitFailureDoesNotInvalidateCaches(t *testing.T) {
	s, mock, rewards := testService(t)
	input := PurchaseRequest{Count: 5, ConfigVersion: 1}
	mock.ExpectBegin()
	expectClaim(mock, "purchase", 2, "commit-failure", input, nil)
	expectConfig(mock, purchaseConfig(), true)
	expectUser(mock, 2, true)
	expectAccount(mock, 2, 0, 0, 0, true)
	expectRecharge(mock, 2, nil)
	mock.ExpectQuery(`SELECT t.fragment_id,t.name,t.enabled,COALESCE`).WithArgs(int64(2)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "enabled", "balance"}).AddRow(DefaultFragmentID, DefaultFragmentName, true, 0))
	mock.ExpectQuery(`UPDATE users SET balance=balance-`).WithArgs("1.25", int64(2)).
		WillReturnRows(sqlmock.NewRows([]string{"balance"}).AddRow("8.75000000"))
	mock.ExpectQuery(`INSERT INTO lottery_chance_purchases`).WithArgs("operation-1", int64(2), "legacy-5", 5, "1.25", "8.75000000", int64(1)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at"}).AddRow(12, testTime))
	mock.ExpectExec(`INSERT INTO redeem_codes`).WithArgs("LOTTERY-P-12", "lottery_purchase", "-1.25", int64(2), testTime, "余额兑换抽奖次数：5 次").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lottery_accounts SET granted_chances`).WithArgs(5, int64(2)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lottery_operations SET result`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit().WillReturnError(errors.New("forced commit failure"))
	_, err := s.PurchaseChances(context.Background(), 2, "commit-failure", input)
	require.ErrorContains(t, err, "forced commit failure")
	require.Zero(t, rewards.after)
}
