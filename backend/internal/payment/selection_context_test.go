package payment

import (
	"context"
	"database/sql"
	"strconv"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestCouponQuoteInstanceSelection(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	_, err = db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() { _ = client.Close() })
	ctx := context.Background()
	for i, fee := range []float64{1, 4} {
		_, err = client.PaymentProviderInstance.Create().SetProviderKey(TypeStripe).SetConfig(`{"currency":"USD"}`).
			SetSortOrder(i).SetSupportedTypes("card").SetFeeRate(fee).Save(ctx)
		require.NoError(t, err)
	}
	lb := NewDefaultLoadBalancer(client, nil)
	quotedCtx := WithInstanceQuote(ctx, "card", func(inst *dbent.PaymentProviderInstance) (*InstanceQuote, error) {
		rate, _, err := ResolveOrderInstanceFee(inst, TypeStripe, "card", 0)
		return &InstanceQuote{FeeRate: rate, PayAmount: 100 + rate}, err
	})
	selectOne := func(ctx context.Context) *InstanceSelection {
		t.Helper()
		s, err := lb.SelectInstance(ctx, "", TypeStripe, StrategyRoundRobin, 100)
		require.NoError(t, err)
		return s
	}
	preview := WithInstanceSelection(quotedCtx, "", true)
	first := selectOne(preview)
	require.Equal(t, first.InstanceID, selectOne(preview).InstanceID)
	require.Equal(t, first.InstanceID, selectOne(quotedCtx).InstanceID)
	second := selectOne(quotedCtx)
	require.NotEqual(t, first.InstanceID, second.InstanceID)
	require.NotEqual(t, first.Quote.PayAmount, second.Quote.PayAmount)
	pinned := WithInstanceSelection(quotedCtx, first.InstanceID, false)
	actual := selectOne(pinned)
	require.Equal(t, first.InstanceID, actual.InstanceID)
	require.Equal(t, first.Quote, actual.Quote)
	id, err := strconv.ParseInt(first.InstanceID, 10, 64)
	require.NoError(t, err)
	_, err = client.PaymentProviderInstance.UpdateOneID(id).SetLimits(`{"stripe":{"dailyLimit":50}}`).Save(ctx)
	require.NoError(t, err)
	_, err = lb.SelectInstance(pinned, "", TypeStripe, StrategyRoundRobin, 100)
	require.Error(t, err)
	require.Equal(t, second.InstanceID, selectOne(preview).InstanceID)
	_, err = client.PaymentProviderInstance.UpdateOneID(id).SetLimits("").SetSupportedTypes("link").Save(ctx)
	require.NoError(t, err)
	_, err = lb.SelectInstance(pinned, "", TypeStripe, StrategyRoundRobin, 100)
	require.Error(t, err)
	_, err = client.PaymentProviderInstance.UpdateOneID(id).SetSupportedTypes("card").SetEnabled(false).Save(ctx)
	require.NoError(t, err)
	_, err = lb.SelectInstance(pinned, "", TypeStripe, StrategyRoundRobin, 100)
	require.Error(t, err)
}
