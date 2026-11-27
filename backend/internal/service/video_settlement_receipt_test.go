//go:build unit

package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

type videoReceiptRaceRepo struct {
	UsageBillingRepository
	reads  int
	stored json.RawMessage
}

func (r *videoReceiptRaceRepo) GetSettlementReceipt(context.Context, string, int64) (json.RawMessage, error) {
	r.reads++
	if r.reads == 1 {
		return nil, nil
	}
	return r.stored, nil
}

func (r *videoReceiptRaceRepo) Apply(context.Context, *UsageBillingCommand) (*UsageBillingApplyResult, error) {
	return nil, ErrUsageBillingRequestConflict
}

func TestVideoSettlementRaceConfirmsCommittedTaskAfterMutableCommandConflict(t *testing.T) {
	expected := &videoSettlementReceipt{TaskID: "video_proxy_53f254d0-d170-490f-bb44-1188c1b554ba",
		UserID: 1, APIKeyID: 2, AccountID: 3, ConnectionFingerprint: "bound", TariffFingerprint: "quoted",
		BaseCost: 1.5, RateMultiplier: 2, BilledSeconds: 30}
	raw, err := json.Marshal(usageSettlementReceipt{Version: 1, Video: expected})
	require.NoError(t, err)
	repo := &videoReceiptRaceRepo{stored: raw}
	confirmed, err := confirmVideoSettlement(context.Background(), repo, expected)
	require.NoError(t, err)
	require.False(t, confirmed, "second poll may begin before the first transaction commits")
	ctx := context.WithValue(context.Background(), videoSettlementKey{}, expected)
	_, err = applyUsageBilling(ctx, StableGrokVideoBillingRequestID(expected.TaskID),
		&UsageLog{Model: "video-model", ActualCost: 3}, &postUsageBillingParams{
			Cost: &CostBreakdown{ActualCost: 3}, APIKey: &APIKey{ID: 2}, User: &User{ID: 1}, Account: &Account{ID: 3},
		}, &billingDeps{}, repo)
	require.NoError(t, err, "an already committed identical video must survive mutable quota policy changes")
	require.Equal(t, 2, repo.reads)
	wrong := *expected
	wrong.TariffFingerprint = "different quote"
	_, err = confirmVideoSettlement(context.Background(), repo, &wrong)
	require.ErrorIs(t, err, ErrUsageBillingRequestConflict)
	wrong = *expected
	wrong.AccountID++
	_, err = confirmVideoSettlement(context.Background(), repo, &wrong)
	require.ErrorIs(t, err, ErrUsageBillingRequestConflict)
	wrong = *expected
	wrong.BaseCost++
	_, err = confirmVideoSettlement(context.Background(), repo, &wrong)
	require.ErrorIs(t, err, ErrUsageBillingRequestConflict)
}
