package lottery

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func purchasePostgres(t *testing.T, price float64) (*Service, *sql.DB, Config) {
	t.Helper()
	s, db := postgresService(t)
	ddl, err := migrations.FS.ReadFile("321_lottery_chance_purchases.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(ddl))
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE redeem_codes(id BIGSERIAL PRIMARY KEY,code VARCHAR(32) NOT NULL UNIQUE,
		type VARCHAR(20) NOT NULL,value NUMERIC(20,8) NOT NULL,status VARCHAR(20) NOT NULL,
		used_by BIGINT REFERENCES users(id),used_at TIMESTAMPTZ,created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),notes TEXT)`)
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE users SET balance=100,total_recharged=25 WHERE id IN (2,3)`)
	require.NoError(t, err)
	cfg, err := s.Config(context.Background())
	require.NoError(t, err)
	cfg.Enabled = true
	cfg.BalancePurchase = BalancePurchaseConfig{Enabled: true, UnitPrice: price}
	cfg, err = s.SaveConfig(context.Background(), 1, *cfg)
	require.NoError(t, err)
	return s, db, *cfg
}
func purchaseTotals(t *testing.T, db *sql.DB, userID int64) (balance float64, granted, purchases int64) {
	t.Helper()
	require.NoError(t, db.QueryRow(`SELECT balance FROM users WHERE id=$1`, userID).Scan(&balance))
	require.NoError(t, db.QueryRow(`SELECT COALESCE((SELECT granted_chances FROM lottery_accounts WHERE user_id=$1),0)`, userID).Scan(&granted))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_chance_purchases WHERE user_id=$1`, userID).Scan(&purchases))
	return
}

func TestPostgresLotteryPurchaseAllBundlesCanDrawWithoutNewRecharge(t *testing.T) {
	s, db, cfg := purchasePostgres(t, .1)
	ctx := context.Background()
	require.Len(t, cfg.BalancePurchase.Options, 6)
	total := 0
	for i, count := range []int{1, 5, 10, 20, 50, 100} {
		require.Equal(t, fmt.Sprintf("legacy-%d", count), cfg.BalancePurchase.Options[i].ID)
		got, err := s.PurchaseChances(ctx, 2, fmt.Sprintf("bundle-%d", count), PurchaseRequest{Count: count, ConfigVersion: cfg.Version})
		require.NoError(t, err)
		total += count
		require.Equal(t, count, got.Count)
		require.Equal(t, cfg.Version, got.ConfigVersion)
		require.Equal(t, decimal.NewFromFloat(.1).Mul(decimal.NewFromInt(int64(count))).InexactFloat64(), got.Cost)
		require.InDelta(t, 100-float64(total)*.1, got.Balance, 1e-8)
		require.Equal(t, int64(total), got.Account.AvailableChances)
		require.False(t, got.Replayed)
	}
	balance, granted, purchases := purchaseTotals(t, db, 2)
	require.Equal(t, int64(186), granted)
	require.Equal(t, int64(6), purchases)
	require.InDelta(t, 81.4, balance, 1e-8)
	var recharged float64
	var manual, paymentOrders int64
	require.NoError(t, db.QueryRow(`SELECT total_recharged FROM users WHERE id=2`).Scan(&recharged))
	require.Equal(t, 25.0, recharged)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_grants`).Scan(&manual))
	require.Zero(t, manual)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM payment_orders`).Scan(&paymentOrders))
	require.Zero(t, paymentOrders)
	var deductions int64
	var spent float64
	require.NoError(t, db.QueryRow(`SELECT COUNT(*),SUM(value) FROM redeem_codes WHERE type='lottery_purchase' AND status='used' AND used_by=2 AND value<0`).Scan(&deductions, &spent))
	require.Equal(t, int64(6), deductions)
	require.Equal(t, -18.6, spent)
	state, err := s.Current(ctx, 2)
	require.NoError(t, err)
	require.Zero(t, state.Account.EarnedChances)
	require.Zero(t, state.Account.EffectiveRechargeCNY)
	batch, err := s.Draw(ctx, 2, "use-purchased-chance", 1)
	require.NoError(t, err)
	require.Equal(t, int64(185), batch.Account.AvailableChances)
	require.Equal(t, int64(1), batch.Account.UsedChances)
}

func TestPostgresLotteryPurchaseRequiresFullBalanceAndAllowsExactCost(t *testing.T) {
	for _, funds := range []float64{-1, 4.99, 5} {
		t.Run(fmt.Sprint(funds), func(t *testing.T) {
			s, db, cfg := purchasePostgres(t, 1)
			_, err := db.Exec(`UPDATE users SET balance=$1 WHERE id=2`, funds)
			require.NoError(t, err)
			got, err := s.PurchaseChances(context.Background(), 2, "funds", PurchaseRequest{Count: 5, ConfigVersion: cfg.Version})
			balance, granted, purchases := purchaseTotals(t, db, 2)
			if funds < 5 {
				require.Error(t, err)
				require.Equal(t, funds, balance)
				require.Zero(t, granted)
				require.Zero(t, purchases)
				return
			}
			require.NoError(t, err)
			require.Zero(t, got.Balance)
			require.Zero(t, balance)
			require.Equal(t, int64(5), granted)
			require.Equal(t, int64(1), purchases)
		})
	}
}

func TestPostgresLotteryPurchaseConcurrentKeysCannotOverdraw(t *testing.T) {
	s, db, cfg := purchasePostgres(t, 1)
	_, err := db.Exec(`UPDATE users SET balance=5 WHERE id=2`)
	require.NoError(t, err)
	var wg sync.WaitGroup
	failures := make([]error, 2)
	for i := range failures {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, failures[i] = s.PurchaseChances(context.Background(), 2, fmt.Sprintf("concurrent-%d", i), PurchaseRequest{Count: 5, ConfigVersion: cfg.Version})
		}(i)
	}
	wg.Wait()
	success := 0
	for _, err := range failures {
		if err == nil {
			success++
		}
	}
	require.Equal(t, 1, success)
	balance, granted, purchases := purchaseTotals(t, db, 2)
	require.Zero(t, balance)
	require.Equal(t, int64(5), granted)
	require.Equal(t, int64(1), purchases)
}

func TestPostgresLotteryPurchaseSameKeyReplaysOnceAndIsolatedByUser(t *testing.T) {
	s, db, cfg := purchasePostgres(t, .25)
	ctx := context.Background()
	input := PurchaseRequest{Count: 10, ConfigVersion: cfg.Version}
	const requests = 8
	results := make([]*ChancePurchase, requests)
	failures := make([]error, requests)
	var wg sync.WaitGroup
	for i := range requests {
		wg.Add(1)
		go func(i int) { defer wg.Done(); results[i], failures[i] = s.PurchaseChances(ctx, 2, "shared-key", input) }(i)
	}
	wg.Wait()
	replays := 0
	for i, err := range failures {
		require.NoError(t, err)
		require.Equal(t, results[0].ID, results[i].ID)
		if results[i].Replayed {
			replays++
		}
	}
	require.Equal(t, requests-1, replays)
	balance, granted, purchases := purchaseTotals(t, db, 2)
	require.Equal(t, 97.5, balance)
	require.Equal(t, int64(10), granted)
	require.Equal(t, int64(1), purchases)
	_, err := s.PurchaseChances(ctx, 2, "shared-key", PurchaseRequest{Count: 5, ConfigVersion: cfg.Version})
	require.Error(t, err)
	other, err := s.PurchaseChances(ctx, 3, "shared-key", input)
	require.NoError(t, err)
	require.NotEqual(t, results[0].ID, other.ID)
	cfg.Enabled, cfg.BalancePurchase.Enabled = false, false
	_, err = s.SaveConfig(ctx, 1, cfg)
	require.NoError(t, err)
	replay, err := s.PurchaseChances(ctx, 2, "shared-key", input)
	require.NoError(t, err)
	require.True(t, replay.Replayed)
	require.Equal(t, results[0].ID, replay.ID)
	require.Equal(t, 2, s.rewards.(*testRewards).after)
}

func TestPostgresLotteryPurchaseLedgerFailureRollsBackDebitAndCanRetry(t *testing.T) {
	for _, table := range []string{"lottery_chance_purchases", "redeem_codes"} {
		t.Run(table, func(t *testing.T) {
			s, db, cfg := purchasePostgres(t, .25)
			_, err := db.Exec(`CREATE FUNCTION reject_purchase() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'forced purchase ledger failure'; END $$;
			CREATE TRIGGER reject_purchase BEFORE INSERT ON ` + table + ` FOR EACH ROW EXECUTE FUNCTION reject_purchase()`)
			require.NoError(t, err)
			input := PurchaseRequest{Count: 5, ConfigVersion: cfg.Version}
			_, err = s.PurchaseChances(context.Background(), 2, "retry", input)
			require.ErrorContains(t, err, "forced purchase ledger failure")
			balance, granted, purchases := purchaseTotals(t, db, 2)
			require.Equal(t, 100.0, balance)
			require.Zero(t, granted)
			require.Zero(t, purchases)
			require.Zero(t, s.rewards.(*testRewards).after)
			var operations, history int64
			require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_operations WHERE kind='purchase'`).Scan(&operations))
			require.Zero(t, operations)
			require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM redeem_codes`).Scan(&history))
			require.Zero(t, history)
			_, err = db.Exec(`DROP TRIGGER reject_purchase ON ` + table)
			require.NoError(t, err)
			got, err := s.PurchaseChances(context.Background(), 2, "retry", input)
			require.NoError(t, err)
			require.Equal(t, 98.75, got.Balance)
			require.Equal(t, 1, s.rewards.(*testRewards).after)
		})
	}
}

func TestPostgresLotteryPurchasePreservesEightDecimalPrecision(t *testing.T) {
	s, db, cfg := purchasePostgres(t, .00000001)
	got, err := s.PurchaseChances(context.Background(), 2, "precision", PurchaseRequest{Count: 100, ConfigVersion: cfg.Version})
	require.NoError(t, err)
	require.Equal(t, .000001, got.Cost)
	var cost, balance string
	require.NoError(t, db.QueryRow(`SELECT cost::text,balance_after::text FROM lottery_chance_purchases WHERE id=$1`, got.ID).Scan(&cost, &balance))
	require.Equal(t, "0.00000100", cost)
	require.Equal(t, "99.99999900", balance)
}

func TestPostgresLotteryPurchaseSafeIntegerOverflowCannotDebit(t *testing.T) {
	s, db, cfg := purchasePostgres(t, 1)
	_, err := db.Exec(`INSERT INTO lottery_accounts(user_id,granted_chances) VALUES(2,9007199254740990)`)
	require.NoError(t, err)
	_, err = s.PurchaseChances(context.Background(), 2, "overflow", PurchaseRequest{Count: 5, ConfigVersion: cfg.Version})
	require.Error(t, err)
	balance, granted, purchases := purchaseTotals(t, db, 2)
	require.Equal(t, 100.0, balance)
	require.Equal(t, int64(9007199254740990), granted)
	require.Zero(t, purchases)
}

func TestPostgresLotteryPurchaseRefundDebtCannotConsumePaidChances(t *testing.T) {
	s, db, cfg := purchasePostgres(t, 1)
	_, err := db.Exec(`INSERT INTO lottery_accounts(user_id,used_chances) VALUES(2,5)`)
	require.NoError(t, err)
	input := PurchaseRequest{Count: 10, ConfigVersion: cfg.Version}
	_, err = s.PurchaseChances(context.Background(), 2, "refund-debt", input)
	require.ErrorContains(t, err, "差额尚未补足")
	balance, granted, purchases := purchaseTotals(t, db, 2)
	require.Equal(t, 100.0, balance)
	require.Zero(t, granted)
	require.Zero(t, purchases)
	_, err = db.Exec(`INSERT INTO payment_orders(user_id,order_type,completed_at,amount,pay_amount,fee_rate,refund_amount,status)
		VALUES(2,'balance',NOW(),250,250,0,0,'COMPLETED')`)
	require.NoError(t, err)
	got, err := s.PurchaseChances(context.Background(), 2, "refund-debt", input)
	require.NoError(t, err)
	require.Equal(t, int64(10), got.Account.AvailableChances)
	require.Equal(t, 90.0, got.Balance)
}

func TestPostgresLotteryPurchaseDynamicOptionsAndRemovedOptionReplay(t *testing.T) {
	s, db, cfg := purchasePostgres(t, .25)
	ctx := context.Background()
	cfg.BalancePurchase.Options = []BalancePurchaseOption{{ID: "three", Count: 3, Cost: .7}, {ID: "discount-three", Count: 3, Cost: .6}, {ID: "seven", Count: 7, Cost: 1.1}}
	saved, err := s.SaveConfig(ctx, 1, cfg)
	require.NoError(t, err)
	input := PurchaseRequest{Count: 3, ConfigVersion: saved.Version, OptionID: "three"}
	got, err := s.PurchaseChances(ctx, 2, "dynamic", input)
	require.NoError(t, err)
	require.Equal(t, .7, got.Cost)
	require.Equal(t, "three", got.OptionID)
	for i, rejected := range []PurchaseRequest{
		{Count: 3, ConfigVersion: saved.Version}, {Count: 7, ConfigVersion: saved.Version, OptionID: "three"},
		{Count: 3, ConfigVersion: saved.Version, OptionID: "unknown"}, {Count: 5, ConfigVersion: saved.Version},
	} {
		_, err = s.PurchaseChances(ctx, 2, fmt.Sprintf("invalid-%d", i), rejected)
		require.Error(t, err)
	}
	_, err = s.PurchaseChances(ctx, 2, "unique-count", PurchaseRequest{Count: 7, ConfigVersion: saved.Version})
	require.NoError(t, err)
	balance, granted, purchases := purchaseTotals(t, db, 2)
	require.Equal(t, 98.2, balance)
	require.Equal(t, int64(10), granted)
	require.Equal(t, int64(2), purchases)
	var value float64
	var notes string
	require.NoError(t, db.QueryRow(`SELECT value,notes FROM redeem_codes WHERE code=$1 AND type='lottery_purchase' AND status='used' AND used_by=2`, fmt.Sprintf("LOTTERY-P-%d", got.ID)).Scan(&value, &notes))
	require.Equal(t, -.7, value)
	require.Contains(t, notes, "3")
	saved.BalancePurchase.Options = saved.BalancePurchase.Options[1:]
	saved, err = s.SaveConfig(ctx, 1, *saved)
	require.NoError(t, err)
	_, err = s.PurchaseChances(ctx, 2, "removed-stale", input)
	require.Error(t, err)
	_, err = s.PurchaseChances(ctx, 2, "removed-current", PurchaseRequest{Count: 3, ConfigVersion: saved.Version, OptionID: "three"})
	require.Error(t, err)
	replay, err := s.PurchaseChances(ctx, 2, "dynamic", input)
	require.NoError(t, err)
	require.True(t, replay.Replayed)
	require.Equal(t, got.ID, replay.ID)
	saved.BalancePurchase.Enabled = false
	saved.BalancePurchase.Options = []BalancePurchaseOption{}
	saved, err = s.SaveConfig(ctx, 1, *saved)
	require.NoError(t, err)
	state, err := s.Current(ctx, 2)
	require.NoError(t, err)
	require.NotNil(t, state.Config.BalancePurchase.Options)
	require.Empty(t, state.Config.BalancePurchase.Options)
}
