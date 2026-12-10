package lottery

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func couponPrize() Prize {
	id := int64(9)
	return Prize{ID: "coupon", Name: "充值优惠券", Type: PrizeCoupon, CouponTemplateID: &id, CouponName: "满100减10", Probability: 100, Enabled: true}
}

func TestCouponPrizeValidationAndSnapshot(t *testing.T) {
	p := couponPrize()
	require.NoError(t, validatePrize(p))
	for _, id := range []int64{0, -1, 9007199254740992} {
		p.CouponTemplateID = &id
		require.Error(t, validatePrize(p))
	}
	p.CouponTemplateID = nil
	require.Error(t, validatePrize(p))
	p = cleanPrize(couponPrize())
	require.Equal(t, snapshot(p), snapshot(rewardPrize(snapshot(p))))
	raw, err := json.Marshal(snapshot(p))
	require.NoError(t, err)
	require.Contains(t, string(raw), `"coupon_template_id":9`)
	p.Type = PrizeNone
	p = cleanPrize(p)
	require.Nil(t, p.CouponTemplateID)
	require.Empty(t, p.CouponName)
}

func TestCouponDrawGrantsBeforeCommitAndReplaysWithoutGrant(t *testing.T) {
	s, mock, rewards := testService(t)
	cfg := testConfig(couponPrize())
	expectDrawStart(mock, cfg, 1, 1)
	mock.ExpectExec(`UPDATE lottery_accounts SET used_chances`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lottery_prize_inventory`).WithArgs("coupon").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`INSERT INTO lottery_draws`).WillReturnRows(sqlmock.NewRows([]string{"id", "drawn_at"}).AddRow(4, testTime))
	mock.ExpectExec(`UPDATE lottery_draws SET status='fulfilled'`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lottery_config SET config`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lottery_operations SET result`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	record := DrawRecord{ID: 4, BatchID: "operation-1", UserID: 2, Prize: snapshot(cfg.Prizes[0]), Status: "fulfilled", Won: true, DrawnAt: testTime}
	expectRecord(mock, record, false)
	ignoreCurrentRefresh(mock, 2)
	batch, err := s.Draw(context.Background(), 2, "draw", 1)
	require.NoError(t, err)
	require.Equal(t, "fulfilled", batch.Results[0].Status)
	require.Equal(t, 1, rewards.calls)
	mock.ExpectBegin()
	expectClaim(mock, "draw", 2, "draw", struct {
		Count int `json:"count"`
	}{1}, batch)
	mock.ExpectCommit()
	expectRecord(mock, record, false)
	ignoreCurrentRefresh(mock, 2)
	replayed, err := s.Draw(context.Background(), 2, "draw", 1)
	require.NoError(t, err)
	require.True(t, replayed.Replayed)
	require.Equal(t, 1, rewards.calls)
}

func TestCouponDrawIssueFailureRollsBackChanceInventoryAndBatch(t *testing.T) {
	for _, count := range []int{1, 10} {
		t.Run(strconv.Itoa(count), func(t *testing.T) {
			s, mock, rewards := testService(t)
			rewards.grantErr = errors.New("coupon issuance limit")
			cfg := testConfig(couponPrize())
			expectDrawStart(mock, cfg, count, int64(count))
			mock.ExpectExec(`UPDATE lottery_accounts SET used_chances`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`UPDATE lottery_prize_inventory`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery(`INSERT INTO lottery_draws`).WillReturnRows(sqlmock.NewRows([]string{"id", "drawn_at"}).AddRow(4, testTime))
			mock.ExpectRollback()
			_, err := s.Draw(context.Background(), 2, "draw", count)
			require.ErrorContains(t, err, "coupon issuance limit")
			require.Zero(t, rewards.after)
		})
	}
}
