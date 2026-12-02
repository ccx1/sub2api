package lottery

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPostgresLotteryPurchasesReadsRealPaymentsAndPreservesHistory(t *testing.T) {
	s, db, cfg := purchasePostgres(t, .25)
	ctx := context.Background()
	first, err := s.PurchaseChances(ctx, 2, "history-alice-first", PurchaseRequest{Count: 5, ConfigVersion: cfg.Version})
	require.NoError(t, err)
	_, err = s.PurchaseChances(ctx, 3, "history-bob", PurchaseRequest{Count: 10, ConfigVersion: cfg.Version})
	require.NoError(t, err)
	last, err := s.PurchaseChances(ctx, 2, "history-alice-last", PurchaseRequest{Count: 10, ConfigVersion: cfg.Version})
	require.NoError(t, err)
	all, err := s.Purchases(ctx, PurchaseListFilter{PageSize: 1})
	require.NoError(t, err)
	require.Equal(t, int64(3), all.Total)
	require.Equal(t, last.ID, all.Items[0].ID)
	require.Equal(t, "alice@example.com", all.Items[0].UserEmail)
	require.Equal(t, last.Cost, all.Items[0].Cost)
	require.Equal(t, last.Balance, all.Items[0].BalanceAfter)
	page, err := s.Purchases(ctx, PurchaseListFilter{Page: 2, PageSize: 1, UserID: 2, Search: "ALICE"})
	require.NoError(t, err)
	require.Equal(t, int64(2), page.Total)
	require.Equal(t, first.ID, page.Items[0].ID)
	require.Equal(t, 5, page.Items[0].Count)

	cfg.Enabled = false
	cfg.BalancePurchase.Enabled = false
	cfg.BalancePurchase.Options = []BalancePurchaseOption{}
	_, err = s.SaveConfig(ctx, 1, cfg)
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE users SET email='A_100%@example.test',status='disabled',deleted_at=NOW() WHERE id=2;
		UPDATE users SET email='AX100X@example.test' WHERE id=3`)
	require.NoError(t, err)
	filtered, err := s.Purchases(ctx, PurchaseListFilter{Search: "a_100%"})
	require.NoError(t, err)
	require.Equal(t, int64(2), filtered.Total)
	require.Len(t, filtered.Items, 2)
	for _, record := range filtered.Items {
		require.Equal(t, int64(2), record.UserID)
		require.Equal(t, "A_100%@example.test", record.UserEmail)
	}
	for _, filter := range []PurchaseListFilter{{Search: "' OR 1=1 --"}, {UserID: 3, Search: "a_100%"}, {Page: 9, PageSize: 20}} {
		page, err = s.Purchases(ctx, filter)
		require.NoError(t, err)
		require.NotNil(t, page.Items)
		require.Empty(t, page.Items)
	}
	balance, granted, count := purchaseTotals(t, db, 2)
	require.Equal(t, last.Balance, balance)
	require.Equal(t, int64(15), granted)
	require.Equal(t, int64(2), count)
}
