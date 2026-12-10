package service

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/coupon"
	"github.com/Wei-Shaw/sub2api/internal/lottery"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func lotteryCouponFixture(t *testing.T) (*lottery.Service, *PaymentService, *sql.DB, *lottery.Config) {
	t.Helper()
	client, db := lotteryAdapterDatabase(t)
	_, err := db.Exec(`ALTER TABLE payment_orders ADD COLUMN id BIGSERIAL PRIMARY KEY`)
	require.NoError(t, err)
	for _, file := range []string{"321_lottery_chance_purchases.sql", "322_lottery_invitation_rewards.sql", "324_lottery_guarantee.sql", "333_recharge_coupons.sql"} {
		raw, err := migrations.FS.ReadFile(file)
		require.NoError(t, err)
		_, err = db.Exec(string(raw))
		require.NoError(t, err)
	}
	svc := lottery.NewService(client, db, NewLotteryRewards(client, nil, nil, nil, nil))
	pay := &PaymentService{entClient: client}
	template, err := pay.SaveCouponTemplate(t.Context(), 0, CouponTemplate{Name: "满100减10", Kind: "fixed", Currency: "CNY", MinAmount: 100, Value: 10, ValidDays: 7, Enabled: true})
	require.NoError(t, err)
	cfg, err := svc.Config(t.Context())
	require.NoError(t, err)
	cfg.Enabled = true
	cfg.Prizes = []lottery.Prize{{ID: "coupon", Name: "幸运优惠券", Type: lottery.PrizeCoupon, CouponTemplateID: &template.ID, Probability: 100, Enabled: true}}
	cfg, err = svc.SaveConfig(t.Context(), 1, *cfg)
	require.NoError(t, err)
	_, err = svc.GrantChances(t.Context(), 1, "coupon-chances", lottery.GrantRequest{UserID: 2, Count: 20, Reason: "测试优惠券"})
	require.NoError(t, err)
	return svc, pay, db, cfg
}

func TestLotteryCouponPostgresDrawReplayAndWallet(t *testing.T) {
	svc, pay, db, cfg := lotteryCouponFixture(t)
	started := time.Now()
	batch, err := svc.Draw(t.Context(), 2, "coupon-ten", 10)
	require.NoError(t, err)
	require.Len(t, batch.Results, 10)
	for _, result := range batch.Results {
		require.Equal(t, "fulfilled", result.Status)
		require.Equal(t, cfg.Prizes[0].CouponTemplateID, result.Prize.CouponTemplateID)
		require.Equal(t, "满100减10", result.Prize.CouponName)
	}
	again, err := svc.Draw(t.Context(), 2, "coupon-ten", 10)
	require.NoError(t, err)
	require.True(t, again.Replayed)
	require.Equal(t, batch.ID, again.ID)
	confirmed, err := svc.Fulfill(t.Context(), 1, batch.Results[0].ID, "confirm-issued-coupon")
	require.NoError(t, err)
	require.Equal(t, "fulfilled", confirmed.Status)
	items, total, err := pay.ListCoupons(t.Context(), 2, 0, "available", "", 1, 20)
	require.NoError(t, err)
	require.Equal(t, 10, total)
	for _, item := range items {
		require.Equal(t, "lottery", item.Source)
		require.Equal(t, 10.0, item.Snapshot.Value)
		require.WithinDuration(t, item.CreatedAt.AddDate(0, 0, 7), item.ExpiresAt, time.Second)
		require.False(t, item.CreatedAt.Before(started.Add(-time.Second)))
	}
	var balance, recharged float64
	require.NoError(t, db.QueryRow(`SELECT balance,total_recharged FROM users WHERE id=2`).Scan(&balance, &recharged))
	require.Equal(t, -10.0, balance)
	require.Zero(t, recharged)
	var entries int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM redeem_codes`).Scan(&entries))
	require.Zero(t, entries)
}

func TestLotteryCouponPostgresUnavailableRollsBackEntireBatch(t *testing.T) {
	for _, limit := range []string{"per_user_limit=1", "max_issues=1", "enabled=false"} {
		t.Run(limit, func(t *testing.T) {
			svc, _, db, cfg := lotteryCouponFixture(t)
			_, err := db.Exec(`UPDATE recharge_coupon_templates SET `+limit+` WHERE id=$1`, *cfg.Prizes[0].CouponTemplateID)
			require.NoError(t, err)
			_, err = svc.Draw(t.Context(), 2, "coupon-ten", 10)
			require.ErrorIs(t, err, coupon.ErrLimit)
			for _, query := range []string{`SELECT COUNT(*) FROM user_recharge_coupons`, `SELECT COUNT(*) FROM lottery_draws`, `SELECT used_chances FROM lottery_accounts WHERE user_id=2`, `SELECT awarded FROM lottery_prize_inventory WHERE prize_id='coupon'`, `SELECT issued_count FROM recharge_coupon_templates`} {
				var count int
				require.NoError(t, db.QueryRow(query).Scan(&count))
				require.Zero(t, count, query)
			}
		})
	}
}

func TestLotteryCouponPostgresConcurrentRequestsPreserveCap(t *testing.T) {
	svc, _, db, cfg := lotteryCouponFixture(t)
	_, err := db.Exec(`UPDATE recharge_coupon_templates SET max_issues=1 WHERE id=$1`, *cfg.Prizes[0].CouponTemplateID)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	errors := make(chan error, 4)
	for i := range 4 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, e := svc.Draw(ctx, 2, fmt.Sprintf("concurrent-coupon-%d", i), 1)
			errors <- e
		}(i)
	}
	wg.Wait()
	close(errors)
	successes := 0
	for err := range errors {
		if err == nil {
			successes++
		} else {
			require.ErrorIs(t, err, coupon.ErrLimit)
		}
	}
	require.Equal(t, 1, successes)
	var used, awarded int
	require.NoError(t, db.QueryRow(`SELECT used_chances FROM lottery_accounts WHERE user_id=2`).Scan(&used))
	require.NoError(t, db.QueryRow(`SELECT awarded FROM lottery_prize_inventory WHERE prize_id='coupon'`).Scan(&awarded))
	require.Equal(t, 1, used)
	require.Equal(t, 1, awarded)
}

func TestLotteryCouponPostgresValidatesTemplateBeforeSaving(t *testing.T) {
	svc, _, db, cfg := lotteryCouponFixture(t)
	id := *cfg.Prizes[0].CouponTemplateID
	_, err := db.Exec(`UPDATE recharge_coupon_templates SET enabled=false WHERE id=$1`, id)
	require.NoError(t, err)
	_, err = svc.SaveConfig(t.Context(), 1, *cfg)
	require.ErrorContains(t, err, "已停发")
	cfg.Prizes[0].Enabled = false
	cfg.Prizes = append(cfg.Prizes, lottery.Prize{ID: "none", Name: "谢谢参与", Type: lottery.PrizeNone, Probability: 100, Enabled: true})
	cfg, err = svc.SaveConfig(t.Context(), 1, *cfg)
	require.NoError(t, err)
	missing := int64(999999)
	cfg.Prizes[0].CouponTemplateID = &missing
	_, err = svc.SaveConfig(t.Context(), 1, *cfg)
	require.ErrorIs(t, err, coupon.ErrUnavailable)
}
