package lottery

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestSaveConfigVersionAndFragmentRuleChangeAreAtomic(t *testing.T) {
	s, mock, _ := testService(t)
	old := testConfig(Prize{ID: "none", Name: "未中奖", Type: PrizeNone, Probability: 100, Enabled: true})
	old.Enabled = false
	input := old
	input.FragmentRule.Balance = .00000001
	mock.ExpectBegin()
	expectUser(mock, 1, false)
	expectConfig(mock, old, true)
	expectFragmentConfigSave(mock)
	mock.ExpectExec(`INSERT INTO lottery_prize_inventory`).WithArgs("none", nil).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lottery_config SET version`).WithArgs(int64(2), sqlmock.AnyArg(), int64(1)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO lottery_config_history`).WithArgs(int64(2), sqlmock.AnyArg(), int64(1)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	got, err := s.SaveConfig(context.Background(), 1, input)
	require.NoError(t, err)
	require.Equal(t, int64(2), got.Version)
	require.Equal(t, int64(2), got.FragmentRule.Version)
	require.False(t, got.RulesLocked)
}

func TestCurrentIncludesGlobalWalletAndPublicRemainingStock(t *testing.T) {
	s, mock, _ := testService(t)
	stock := int64(3)
	cfg := testConfig(Prize{ID: "display", Name: "展示大奖", Type: PrizeCustom, Description: "奖品说明", Probability: 0, Stock: &stock, Enabled: true, DisplayOnly: true})
	expectUser(mock, 2, false)
	expectConfig(mock, cfg, false)
	expectAccount(mock, 2, 2, 1, 19, false)
	rows := sqlmock.NewRows([]string{"amount", "pay", "fee", "refund", "status", "refund_at", "snapshot"}).
		AddRow("250", "103", "3", "0", "COMPLETED", nil, nil).
		AddRow("100", "100", "0", "0", "COMPLETED", nil, `{"currency":"USD"}`)
	expectRecharge(mock, 2, rows)
	mock.ExpectQuery(`SELECT prize_id,stock,awarded FROM lottery_prize_inventory`).WillReturnRows(sqlmock.NewRows([]string{"id", "stock", "awarded"}).AddRow("display", 3, 2))
	mock.ExpectQuery(`SELECT t.fragment_id,t.name,t.enabled,COALESCE`).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "enabled", "balance"}).AddRow(DefaultFragmentID, DefaultFragmentName, true, 0))
	got, err := s.Current(context.Background(), 2)
	require.NoError(t, err)
	require.Equal(t, 100.0, got.Account.EffectiveRechargeCNY)
	require.Equal(t, int64(2), got.Account.EarnedChances)
	require.Equal(t, int64(3), got.Account.AvailableChances)
	require.Equal(t, int64(19), got.Account.Fragments)
	require.Equal(t, int64(1), got.Account.PendingRechargeOrders)
	require.Len(t, got.Config.Prizes, 1)
	require.Equal(t, int64(1), *got.Config.Prizes[0].Stock)
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "display_only")
	require.NotContains(t, string(raw), "probability")
	require.NotContains(t, string(raw), "alice@example.com")
}

func TestPeriodQualificationUsesCompletionWindowNotCreation(t *testing.T) {
	s, mock, _ := testService(t)
	end := testTime.AddDate(0, 0, 1)
	cfg := testConfig(Prize{})
	cfg.RechargeBasis = "period"
	cfg.StartsAt = &testTime
	cfg.EndsAt = &end
	mock.ExpectQuery(`FROM payment_orders WHERE user_id=\$1 AND order_type='balance' AND completed_at IS NOT NULL AND completed_at >= \$2 AND completed_at < \$3`).WithArgs(int64(2), testTime, end).WillReturnRows(sqlmock.NewRows([]string{"amount", "pay", "fee", "refund", "status", "refund_at", "snapshot"}))
	cents, pending, err := s.recharge(context.Background(), 2, cfg)
	require.NoError(t, err)
	require.Zero(t, cents)
	require.Zero(t, pending)
}
