//go:build unit

package service

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestVideoFrozenRecordUsagePreservesAcceptedPriceAndDuration(t *testing.T) {
	for _, rate := range []float64{0, 1.5} {
		t.Run(map[bool]string{true: "zero", false: "paid"}[rate == 0], func(t *testing.T) {
			logs := &openAIRecordUsageLogRepoStub{inserted: true}
			ledger := &settlementRecordRepo{}
			svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, ledger, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
			base := 2.5
			groupID := int64(77)
			key := &APIKey{ID: 10, GroupID: &groupID, Group: &Group{ID: groupID, Platform: PlatformOpenAI,
				Status: StatusActive, Hydrated: true, RateMultiplier: 99, VideoRateMultiplier: 88}}
			result := &OpenAIForwardResult{RequestID: "accepted-video", ResponseID: "video_proxy_53f254d0-d170-490f-bb44-1188c1b554ba", Model: "sora-2",
				VideoTariffFingerprint: "1234567890123456789012345678901234567890123456789012345678901234",
				VideoCount:             1, VideoResolution: VideoBillingResolution720P, VideoDurationSeconds: 30,
				VideoBaseCost: &base, VideoRateMultiplier: &rate, Duration: time.Second}
			require.NoError(t, svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
				Result: result, APIKey: key, User: &User{ID: 20}, Account: &Account{ID: 30, Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
			}))
			require.NotNil(t, logs.lastLog)
			require.InDelta(t, base*rate, logs.lastLog.ActualCost, 1e-12)
			require.Equal(t, base, logs.lastLog.TotalCost)
			require.Equal(t, rate, logs.lastLog.RateMultiplier)
			require.NotNil(t, logs.lastLog.VideoDurationSeconds)
			require.Equal(t, 30, *logs.lastLog.VideoDurationSeconds)
			require.InDelta(t, base*rate, ledger.command.BalanceCost, 1e-12)
		})
	}
}

func TestVideoFrozenCostRejectsUntrustedNumericEvidence(t *testing.T) {
	svc := &OpenAIGatewayService{}
	for _, base := range []float64{-1, math.NaN(), math.Inf(1)} {
		_, err := svc.calculateOpenAIRecordUsageCost(context.Background(), &OpenAIForwardResult{VideoCount: 1, VideoBaseCost: &base},
			nil, nil, 1, 1, 1, 1, UsageTokens{}, "", nil, false, time.Time{})
		require.ErrorContains(t, err, "invalid frozen video cost")
	}
	base := 1.0
	_, err := svc.calculateOpenAIRecordUsageCost(context.Background(), &OpenAIForwardResult{VideoCount: 1, WanBaseCost: &base, WanBilledSeconds: math.NaN()},
		nil, nil, 1, 1, 1, 1, UsageTokens{}, "", nil, false, time.Time{})
	require.ErrorContains(t, err, "invalid billed video duration")
}
