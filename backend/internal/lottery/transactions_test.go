package lottery

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/stretchr/testify/require"
)

func TestGrantReplaysBeforeReadingOrUpdatingUser(t *testing.T) {
	s, mock, _ := testService(t)
	input := GrantRequest{UserID: 2, Count: 5, Reason: "活动补偿"}
	original := GrantRecord{ID: 9, UserID: 2, Count: 5, Reason: input.Reason, OperatorID: 1, CreatedAt: testTime}
	mock.ExpectBegin()
	expectClaim(mock, "grant", 1, "same", input, original)
	mock.ExpectCommit()
	got, err := s.GrantChances(context.Background(), 1, "same", input)
	require.NoError(t, err)
	require.Equal(t, original.ID, got.ID)
}

func TestGrantPersistsAuditAndCountInOneTransaction(t *testing.T) {
	s, mock, _ := testService(t)
	input := GrantRequest{UserID: 2, Count: 5, Reason: "活动补偿"}
	mock.ExpectBegin()
	expectClaim(mock, "grant", 1, "grant", input, nil)
	expectUser(mock, 2, true)
	expectAccount(mock, 2, 0, 0, 0, true)
	mock.ExpectQuery(`INSERT INTO lottery_grants`).WithArgs("operation-1", int64(2), "a***@e***.com", int64(5), input.Reason, int64(1)).WillReturnRows(sqlmock.NewRows([]string{"id", "created_at"}).AddRow(8, testTime))
	mock.ExpectExec(`UPDATE lottery_accounts SET granted_chances`).WithArgs(int64(5), int64(2)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lottery_operations SET result`).WithArgs(sqlmock.AnyArg(), "operation-1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	got, err := s.GrantChances(context.Background(), 1, "grant", input)
	require.NoError(t, err)
	require.Equal(t, int64(8), got.ID)
}

func TestExchangeRollsBackFragmentsWhenRewardFails(t *testing.T) {
	s, mock, rewards := testService(t)
	rewards.write = true
	rewards.grantErr = errors.New("reward failed")
	cfg := testConfig(Prize{ID: "none", Name: "谢谢参与", Type: PrizeNone, Probability: 100, Enabled: true})
	cfg.FragmentRule.Enabled = true
	mock.ExpectBegin()
	expectClaim(mock, "exchange", 2, "exchange", struct {
		Version int64 `json:"rule_version"`
	}{1}, nil)
	expectConfig(mock, cfg, true)
	expectUser(mock, 2, true)
	expectAccount(mock, 2, 0, 0, 20, true)
	mock.ExpectQuery(`INSERT INTO lottery_exchanges`).WithArgs("operation-1", int64(2), "a***@e***.com", int64(20), float64(1), int64(1), DefaultFragmentName).WillReturnRows(sqlmock.NewRows([]string{"id", "created_at"}).AddRow(5, testTime))
	mock.ExpectExec(`INSERT INTO lottery_wallet_entries`).WithArgs(int64(2), "lottery:exchange:5", int64(-20), DefaultFragmentID, DefaultFragmentName).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lottery_accounts SET fragments`).WithArgs(int64(-20), int64(2)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE users SET balance`).WithArgs(float64(1), int64(2)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectRollback()
	_, err := s.Exchange(context.Background(), 2, "exchange", 1)
	require.ErrorContains(t, err, "reward failed")
	require.Equal(t, 1, rewards.calls)
	require.Equal(t, 0, rewards.after)
}

func TestExchangeCommitsRewardAndInvalidatesAfterCommit(t *testing.T) {
	s, mock, rewards := testService(t)
	rewards.write = true
	cfg := testConfig(Prize{ID: "none", Name: "谢谢参与", Type: PrizeNone, Probability: 100, Enabled: true})
	cfg.FragmentRule.Enabled = true
	mock.ExpectBegin()
	expectClaim(mock, "exchange", 2, "exchange", struct {
		Version int64 `json:"rule_version"`
	}{1}, nil)
	expectConfig(mock, cfg, true)
	expectUser(mock, 2, true)
	expectAccount(mock, 2, 0, 0, 20, true)
	mock.ExpectQuery(`INSERT INTO lottery_exchanges`).WillReturnRows(sqlmock.NewRows([]string{"id", "created_at"}).AddRow(5, testTime))
	mock.ExpectExec(`INSERT INTO lottery_wallet_entries`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lottery_accounts SET fragments`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE users SET balance`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lottery_accounts SET exchanged_balance`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lottery_operations SET result`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	got, err := s.Exchange(context.Background(), 2, "exchange", 1)
	require.NoError(t, err)
	require.Equal(t, "fulfilled", got.Status)
	require.Equal(t, 1, rewards.after)
}

func TestExchangeReplayIgnoresDisabledOrChangedRule(t *testing.T) {
	s, mock, rewards := testService(t)
	original := ExchangeRecord{ID: 5, UserID: 2, Fragments: 20, Balance: 1, RuleVersion: 1, Status: "fulfilled"}
	mock.ExpectBegin()
	expectClaim(mock, "exchange", 2, "same", struct {
		Version int64 `json:"rule_version"`
	}{1}, original)
	mock.ExpectCommit()
	got, err := s.Exchange(context.Background(), 2, "same", 1)
	require.NoError(t, err)
	require.True(t, got.Replayed)
	require.Equal(t, 0, rewards.calls)
}

func TestFulfillClaimsRecordAndRewardInSameTransaction(t *testing.T) {
	s, mock, rewards := testService(t)
	rewards.write = true
	r := DrawRecord{ID: 4, UserID: 2, Prize: snapshot(Prize{ID: "balance", Type: PrizeBalance, Amount: 1}), Status: "pending", DrawnAt: testTime}
	mock.ExpectBegin()
	expectClaim(mock, "fulfill", 1, "fulfill", struct {
		ID int64 `json:"id"`
	}{4}, nil)
	expectRecord(mock, r, false)
	expectUser(mock, 2, true)
	expectRecord(mock, r, true)
	mock.ExpectExec(`UPDATE users SET balance`).WithArgs(float64(1), int64(2)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lottery_draws SET status='fulfilled'`).WithArgs(int64(1), int64(4)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lottery_operations SET result`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	got, err := s.Fulfill(context.Background(), 1, 4, "fulfill")
	require.NoError(t, err)
	require.Equal(t, "fulfilled", got.Status)
	require.Equal(t, 1, rewards.calls)
	require.Equal(t, 1, rewards.after)
}

func TestFulfillDifferentKeyCannotGrantCompletedRewardAgain(t *testing.T) {
	s, mock, rewards := testService(t)
	r := DrawRecord{ID: 4, UserID: 2, Status: "fulfilled", DrawnAt: testTime}
	mock.ExpectBegin()
	expectClaim(mock, "fulfill", 1, "another", struct {
		ID int64 `json:"id"`
	}{4}, nil)
	expectRecord(mock, r, false)
	expectUser(mock, 2, true)
	expectRecord(mock, r, true)
	mock.ExpectExec(`UPDATE lottery_operations SET result`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	_, err := s.Fulfill(context.Background(), 1, 4, "another")
	require.NoError(t, err)
	require.Equal(t, 0, rewards.calls)
	require.Equal(t, 0, rewards.after)
}

func TestTransactionRollsBackPartialCallback(t *testing.T) {
	s, mock, _ := testService(t)
	mock.ExpectBegin()
	mock.ExpectRollback()
	err := s.withTx(context.Background(), func(ctx context.Context) error { require.NotNil(t, ent.TxFromContext(ctx)); return errors.New("stop") })
	require.ErrorContains(t, err, "stop")
}
