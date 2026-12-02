package lottery

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPostgresRealPaymentPrincipalStatusesAndRefundDebt(t *testing.T) {
	s, db := postgresService(t)
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO payment_orders(user_id,order_type,completed_at,amount,pay_amount,fee_rate,refund_amount,status,refund_at,provider_snapshot) VALUES
	(2,'balance',NOW(),200,103,3,200,'REFUND_REQUESTED',NULL,NULL),
	(2,'balance',NOW(),100,103,3,100,'REFUND_PENDING',NULL,NULL),
	(2,'balance',NOW(),100,103,3,100,'REFUND_FAILED',NULL,NULL),
	(2,'balance',NOW(),200,103,3,50,'PARTIALLY_REFUNDED',NOW(),NULL),
	(2,'balance',NOW(),100,103,3,100,'REFUNDED',NOW(),NULL),
	(2,'balance',NOW(),100,100,0,0,'COMPLETED',NULL,'{"currency":"USD"}'),
	(2,'balance',NOW(),100,100,0,0,'COMPLETED',NULL,'{"currency":"USD","lottery_qualification":{"version":1,"currency":"USD","principal_cny":"720.00","principal":"100","cny_rate":"7.2"}}'),
	(2,'balance',NULL,500,500,0,0,'PAID',NULL,NULL),
	(2,'subscription',NOW(),500,500,0,0,'COMPLETED',NULL,NULL),
	(3,'balance',NOW(),500,500,0,0,'COMPLETED',NULL,NULL)`)
	require.NoError(t, err)
	state, err := s.Current(ctx, 2)
	require.NoError(t, err)
	require.Equal(t, 1095.0, state.Account.EffectiveRechargeCNY)
	require.Equal(t, int64(1), state.Account.PendingRechargeOrders)
	_, err = db.Exec(`DELETE FROM payment_orders`)
	require.NoError(t, err)
	cfg, err := s.Config(ctx)
	require.NoError(t, err)
	cfg.Enabled = true
	_, err = s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO payment_orders(user_id,order_type,completed_at,amount,pay_amount,fee_rate,refund_amount,status)
	 VALUES(2,'balance',NOW(),200,103,3,200,'REFUND_REQUESTED')`)
	require.NoError(t, err)
	_, err = s.Draw(ctx, 2, "before-refund", 1)
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE payment_orders SET status='REFUNDED',refund_at=NOW() WHERE user_id=2`)
	require.NoError(t, err)
	state, err = s.Current(ctx, 2)
	require.NoError(t, err)
	require.Zero(t, state.Account.EarnedChances)
	require.Equal(t, int64(1), state.Account.UsedChances)
	require.Zero(t, state.Account.AvailableChances)
	require.Equal(t, 100.0, state.Account.NextChanceCNY)
	_, err = db.Exec(`INSERT INTO payment_orders(user_id,order_type,completed_at,amount,pay_amount,fee_rate,refund_amount,status) VALUES(2,'balance',NOW(),50,50,0,0,'COMPLETED')`)
	require.NoError(t, err)
	state, err = s.Current(ctx, 2)
	require.NoError(t, err)
	require.Zero(t, state.Account.AvailableChances)
	require.Equal(t, 50.0, state.Account.NextChanceCNY)
	_, err = db.Exec(`INSERT INTO payment_orders(user_id,order_type,completed_at,amount,pay_amount,fee_rate,refund_amount,status) VALUES(2,'balance',NOW(),50,50,0,0,'COMPLETED')`)
	require.NoError(t, err)
	state, err = s.Current(ctx, 2)
	require.NoError(t, err)
	require.Equal(t, int64(1), state.Account.AvailableChances)
}

func TestPostgresPeriodWindowAndHistoricalCeilingFee(t *testing.T) {
	s, db := postgresService(t)
	ctx := context.Background()
	start := s.now().AddDate(0, 0, -1)
	end := s.now().AddDate(0, 0, 1)
	cfg, err := s.Config(ctx)
	require.NoError(t, err)
	cfg.RechargeBasis = "period"
	cfg.StartsAt = &start
	cfg.EndsAt = &end
	_, err = s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO payment_orders(user_id,order_type,completed_at,amount,pay_amount,fee_rate,refund_amount,status) VALUES
	(2,'balance',NOW(),75,51.52,3,0,'COMPLETED'),
	(2,'balance',NOW()-INTERVAL '2 days',500,500,0,0,'COMPLETED'),
	(2,'balance',NOW()+INTERVAL '2 days',500,500,0,0,'COMPLETED')`)
	require.NoError(t, err)
	state, err := s.Current(ctx, 2)
	require.NoError(t, err)
	require.Equal(t, 50.01, state.Account.EffectiveRechargeCNY)
	require.Equal(t, int64(1), state.Account.EarnedChances)
}
