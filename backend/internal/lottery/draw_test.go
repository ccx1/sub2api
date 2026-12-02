package lottery

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func expectDrawStart(mock sqlmock.Sqlmock, cfg Config, count int, granted int64) {
	mock.ExpectBegin()
	expectClaim(mock, "draw", 2, "draw", struct {
		Count int `json:"count"`
	}{count}, nil)
	expectConfig(mock, cfg, true)
	expectUser(mock, 2, true)
	expectAccount(mock, 2, granted, 0, 0, true)
	expectRecharge(mock, 2, nil)
}

func TestTenDrawsAtomicRollbackOnNthFailure(t *testing.T) {
	s, mock, _ := testService(t)
	cfg := testConfig(Prize{ID: "none", Name: "谢谢参与", Type: PrizeNone, Probability: 100, Enabled: true})
	expectDrawStart(mock, cfg, 10, 10)
	mock.ExpectExec(`UPDATE lottery_accounts SET used_chances`).WithArgs(10, int64(2)).WillReturnResult(sqlmock.NewResult(0, 1))
	for i := 0; i < 4; i++ {
		mock.ExpectQuery(`INSERT INTO lottery_draws`).WillReturnRows(sqlmock.NewRows([]string{"id", "drawn_at"}).AddRow(i+1, testTime))
	}
	mock.ExpectQuery(`INSERT INTO lottery_draws`).WillReturnError(errors.New("fifth draw failure"))
	mock.ExpectRollback()
	_, err := s.Draw(context.Background(), 2, "draw", 10)
	require.ErrorContains(t, err, "fifth draw failure")
}

func TestTenDrawsCommitAllResultsOneDeduction(t *testing.T) {
	s, mock, _ := testService(t)
	cfg := testConfig(Prize{ID: "none", Name: "谢谢参与", Type: PrizeNone, Probability: 100, Enabled: true})
	expectDrawStart(mock, cfg, 10, 10)
	mock.ExpectExec(`UPDATE lottery_accounts SET used_chances`).WithArgs(10, int64(2)).WillReturnResult(sqlmock.NewResult(0, 1))
	for i := 0; i < 10; i++ {
		mock.ExpectQuery(`INSERT INTO lottery_draws`).WillReturnRows(sqlmock.NewRows([]string{"id", "drawn_at"}).AddRow(i+1, testTime))
	}
	mock.ExpectExec(`UPDATE lottery_config SET config`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lottery_operations SET result`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	for i := 0; i < 10; i++ {
		r := DrawRecord{ID: int64(i + 1), BatchID: "operation-1", UserID: 2, MaskedAccount: "a***@e***.com", DrawnAt: testTime, Prize: snapshot(cfg.Prizes[0]), Status: "none", ConfigVersion: 1}
		expectRecord(mock, r, false)
	}
	ignoreCurrentRefresh(mock, 2)
	got, err := s.Draw(context.Background(), 2, "draw", 10)
	require.NoError(t, err)
	require.Len(t, got.Results, 10)
	require.Equal(t, int64(0), got.Account.AvailableChances)
	require.Equal(t, int64(10), got.Account.UsedChances)
}

func TestDrawInsufficientDoesNotDeductOrReserve(t *testing.T) {
	s, mock, _ := testService(t)
	cfg := testConfig(Prize{ID: "none", Name: "谢谢参与", Type: PrizeNone, Probability: 100, Enabled: true})
	expectDrawStart(mock, cfg, 10, 9)
	mock.ExpectRollback()
	_, err := s.Draw(context.Background(), 2, "draw", 10)
	require.ErrorContains(t, err, "次数不足")
}

func TestDrawReplayBeforeActivityOrChanceChecks(t *testing.T) {
	s, mock, _ := testService(t)
	record := DrawRecord{ID: 4, UserID: 2, Status: "none", DrawnAt: testTime}
	original := DrawBatch{ID: "operation-1", Count: 1, Results: []DrawRecord{record}, Account: AccountSummary{UsedChances: 1}}
	mock.ExpectBegin()
	expectClaim(mock, "draw", 2, "draw", struct {
		Count int `json:"count"`
	}{1}, original)
	mock.ExpectCommit()
	expectRecord(mock, record, false)
	ignoreCurrentRefresh(mock, 2)
	got, err := s.Draw(context.Background(), 2, "draw", 1)
	require.NoError(t, err)
	require.True(t, got.Replayed)
	require.Equal(t, int64(4), got.Results[0].ID)
}

func TestStockExhaustionFallsToNoneWithoutReroll(t *testing.T) {
	s, mock, _ := testService(t)
	mock.ExpectExec(`UPDATE lottery_prize_inventory`).WithArgs("last").WillReturnResult(sqlmock.NewResult(0, 0))
	p, err := s.reserve(context.Background(), Prize{ID: "last", Type: PrizeBalance, Amount: 20})
	require.NoError(t, err)
	require.Equal(t, PrizeNone, p.Type)
}

func TestFragmentAwardSharesDrawTransaction(t *testing.T) {
	s, mock, _ := testService(t)
	cfg := testConfig(Prize{ID: "fragment", Name: "碎片", Type: PrizeFragment, FragmentCount: 2, Probability: 100, Enabled: true})
	mock.ExpectExec(`UPDATE lottery_prize_inventory`).WithArgs("fragment").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`INSERT INTO lottery_draws`).WillReturnRows(sqlmock.NewRows([]string{"id", "drawn_at"}).AddRow(7, testTime))
	mock.ExpectExec(`INSERT INTO lottery_wallet_entries`).WithArgs(int64(2), "lottery:draw:7", int64(2), DefaultFragmentID, DefaultFragmentName).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lottery_accounts SET fragments`).WithArgs(int64(2), int64(2)).WillReturnResult(sqlmock.NewResult(0, 1))
	r, err := s.insertDraw(context.Background(), 2, "alice@example.com", cfg, "batch", 0, nil)
	require.NoError(t, err)
	require.Equal(t, "fulfilled", r.Status)
}
