//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAccountListStatsPostgresLocalCostAndWindowBoundaries(t *testing.T) {
	ctx := context.Background()
	f := newBatchBillingFixture(t, testEntClient(t), 100)
	r := newUsageLogRepositoryWithSQL(testEntClient(t), integrationDB)
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	until := start.Add(30 * time.Minute)
	for index, at := range []time.Time{start.Add(-time.Second), start, until.Add(-time.Second), until} {
		accountCost, rate := 3.0, 2.0
		usage := &service.UsageLog{UserID: f.userID, APIKeyID: f.keyA, AccountID: f.accountP, RequestID: "account-list-fixture-" + at.Format(time.RFC3339Nano), Model: "list-model", InputTokens: 10, OutputTokens: 2, TotalCost: 5, ActualCost: 4, AccountStatsCost: &accountCost, AccountRateMultiplier: &rate, CreatedAt: at, SLAExcluded: index == 1}
		_, err := r.Create(ctx, usage)
		require.NoError(t, err)
	}
	got, err := r.GetAccountListStatsBatch(ctx, []int64{f.accountP, f.accountQ}, start, until)
	require.NoError(t, err)
	require.Equal(t, int64(2), got[f.accountP].Requests)
	require.Equal(t, int64(24), got[f.accountP].Tokens)
	require.InDelta(t, 12.0, got[f.accountP].Cost, 1e-9)
	require.InDelta(t, 10.0, got[f.accountP].StandardCost, 1e-9)
	require.InDelta(t, 8.0, got[f.accountP].UserCost, 1e-9)
	require.Zero(t, got[f.accountQ].Requests)
}
