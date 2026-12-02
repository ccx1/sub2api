package lottery

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	app "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestSameKeyDifferentPayloadRollsBackWithoutMutation(t *testing.T) {
	s, mock, _ := testService(t)
	input := GrantRequest{UserID: 2, Count: 6, Reason: "补偿"}
	kh, _, err := operationHashes("same", input)
	require.NoError(t, err)
	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO lottery_operations`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT id,request_hash,result FROM lottery_operations`).WithArgs("grant", int64(1), kh).WillReturnRows(sqlmock.NewRows([]string{"id", "request_hash", "result"}).AddRow("existing", "different-hash", `{}`))
	mock.ExpectRollback()
	_, err = s.GrantChances(context.Background(), 1, "same", input)
	require.Equal(t, 409, app.Code(err))
}

func TestConfirmedRefundLeavesNoChanceEvenWithOriginalFullPayment(t *testing.T) {
	s, mock, _ := testService(t)
	cfg := testConfig(Prize{ID: "none", Name: "未中奖", Type: PrizeNone, Probability: 100, Enabled: true})
	mock.ExpectBegin()
	expectClaim(mock, "draw", 2, "draw", struct {
		Count int `json:"count"`
	}{1}, nil)
	expectConfig(mock, cfg, true)
	expectUser(mock, 2, true)
	expectAccount(mock, 2, 0, 1, 0, true)
	rows := sqlmock.NewRows([]string{"amount", "pay", "fee", "refund", "status", "refund_at", "snapshot"}).AddRow("100", "100", "0", "100", "REFUNDED", testTime, nil)
	expectRecharge(mock, 2, rows)
	mock.ExpectRollback()
	_, err := s.Draw(context.Background(), 2, "draw", 1)
	require.ErrorContains(t, err, "次数不足")
}

func TestInventoryConditionalClaimOnlyOneWinner(t *testing.T) {
	s, mock, _ := testService(t)
	prize := Prize{ID: "last", Type: PrizeBalance, Amount: 20}
	mock.ExpectExec(`UPDATE lottery_prize_inventory SET awarded=awarded\+1\s+WHERE prize_id=\$1 AND \(stock IS NULL OR awarded<stock\)`).WithArgs("last").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lottery_prize_inventory SET awarded=awarded\+1\s+WHERE prize_id=\$1 AND \(stock IS NULL OR awarded<stock\)`).WithArgs("last").WillReturnResult(sqlmock.NewResult(0, 0))
	first, err := s.reserve(context.Background(), prize)
	require.NoError(t, err)
	require.Equal(t, PrizeBalance, first.Type)
	second, err := s.reserve(context.Background(), prize)
	require.NoError(t, err)
	require.Equal(t, PrizeNone, second.Type)
}

func TestPersonalRecordsIgnoreCallerSuppliedOtherUser(t *testing.T) {
	s, mock, _ := testService(t)
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM lottery_draws WHERE TRUE AND user_id=\$1`).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT .+ FROM lottery_draws WHERE TRUE AND user_id=\$1 ORDER BY id DESC LIMIT \$2 OFFSET \$3`).WithArgs(int64(2), 20, 0).WillReturnRows(sqlmock.NewRows(strings.Split(drawColumns, ",")))
	page, err := s.Records(context.Background(), 2, ListFilter{UserID: 999})
	require.NoError(t, err)
	require.Empty(t, page.Items)
}

func TestSaveConfigCannotRewriteConsumedQualificationRules(t *testing.T) {
	s, mock, _ := testService(t)
	old := testConfig(Prize{ID: "none", Name: "未中奖", Type: PrizeNone, Probability: 100, Enabled: true})
	old.RulesLocked = true
	next := old
	next.ThresholdCNY = 1
	mock.ExpectBegin()
	expectUser(mock, 1, false)
	expectConfig(mock, old, true)
	mock.ExpectRollback()
	_, err := s.SaveConfig(context.Background(), 1, next)
	require.Equal(t, 409, app.Code(err))
}

func TestSaveConfigRejectsStockBelowAwardedWithoutResettingInventory(t *testing.T) {
	s, mock, _ := testService(t)
	cfg := testConfig(Prize{ID: "none", Name: "未中奖", Type: PrizeNone, Probability: 100, Enabled: true})
	mock.ExpectBegin()
	expectUser(mock, 1, false)
	expectConfig(mock, cfg, true)
	expectFragmentConfigSave(mock)
	mock.ExpectExec(`INSERT INTO lottery_prize_inventory.+ON CONFLICT\(prize_id\) DO UPDATE SET stock=EXCLUDED.stock.+awarded<=EXCLUDED.stock`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	_, err := s.SaveConfig(context.Background(), 1, cfg)
	require.ErrorContains(t, err, "库存")
}

func TestCustomConfirmationNeverCallsAutomaticRewardAdapter(t *testing.T) {
	s, mock, rewards := testService(t)
	r := DrawRecord{ID: 4, UserID: 2, Prize: snapshot(Prize{ID: "custom", Type: PrizeCustom, Description: "人工发放"}), Status: "pending", DrawnAt: testTime}
	mock.ExpectBegin()
	expectClaim(mock, "fulfill", 1, "custom", struct {
		ID int64 `json:"id"`
	}{4}, nil)
	expectRecord(mock, r, false)
	expectUser(mock, 2, true)
	expectRecord(mock, r, true)
	mock.ExpectExec(`UPDATE lottery_draws SET status='fulfilled'`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lottery_operations SET result`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	got, err := s.Fulfill(context.Background(), 1, 4, "custom")
	require.NoError(t, err)
	require.Equal(t, "fulfilled", got.Status)
	require.Zero(t, rewards.calls)
	raw, err := json.Marshal(got.Prize)
	require.NoError(t, err)
	require.Contains(t, string(raw), "人工发放")
}

func TestAutomaticRewardFailureLeavesOriginalResultPending(t *testing.T) {
	s, mock, rewards := testService(t)
	rewards.write = true
	rewards.grantErr = errors.New("temporary grant failure")
	r := DrawRecord{ID: 4, UserID: 2, Prize: snapshot(Prize{ID: "balance", Type: PrizeBalance, Amount: 1}), Status: "pending", DrawnAt: testTime}
	mock.ExpectBegin()
	expectRecord(mock, r, false)
	expectUser(mock, 2, true)
	expectRecord(mock, r, true)
	mock.ExpectExec(`UPDATE users SET balance`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectRollback()
	mock.ExpectExec(`UPDATE lottery_draws SET error=\$1 WHERE id=\$2 AND status='pending'`).WithArgs("自动发奖暂未完成，请管理员重试", int64(4)).WillReturnResult(sqlmock.NewResult(0, 1))
	err := s.fulfillAutomatic(context.Background(), 4)
	require.ErrorContains(t, err, "temporary grant failure")
	require.Zero(t, rewards.after)
}

func TestStaleExchangeVersionCannotDebitWallet(t *testing.T) {
	s, mock, rewards := testService(t)
	cfg := testConfig(Prize{ID: "none", Name: "未中奖", Type: PrizeNone, Probability: 100, Enabled: true})
	cfg.FragmentRule.Enabled = true
	cfg.FragmentRule.Version = 2
	mock.ExpectBegin()
	expectClaim(mock, "exchange", 2, "exchange", struct {
		Version int64 `json:"rule_version"`
	}{1}, nil)
	expectConfig(mock, cfg, true)
	mock.ExpectRollback()
	_, err := s.Exchange(context.Background(), 2, "exchange", 1)
	require.ErrorContains(t, err, "兑换规则已变更")
	require.Zero(t, rewards.calls)
}

func TestWalletEntryReplayNeverCreditsFragmentsTwice(t *testing.T) {
	s, mock, _ := testService(t)
	mock.ExpectExec(`INSERT INTO lottery_wallet_entries`).WithArgs(int64(2), "lottery:draw:4", int64(2), DefaultFragmentID, DefaultFragmentName).WillReturnResult(sqlmock.NewResult(0, 0))
	require.NoError(t, s.addFragments(context.Background(), 2, 2, "lottery:draw:4"))
}
