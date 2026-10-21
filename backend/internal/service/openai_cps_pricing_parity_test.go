package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAICPSBillingKeepsOrdinaryPricingAndTransaction(t *testing.T) {
	for _, test := range []struct {
		name       string
		freeFast   bool
		perRequest bool
	}{
		{name: "priority_custom_price"},
		{name: "free_fast", freeFast: true},
		{name: "explicit_per_request_without_tokens", perRequest: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var baseline *UsageLog
			var baselineCharge float64
			for _, cps := range []bool{false, true} {
				logs := &openAIRecordUsageLogRepoStub{inserted: true}
				billing := &openAIRecordUsageBillingRepoStub{}
				svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, billing,
					&openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
				svc.resolver = NewModelPricingResolver(nil, svc.billingService)
				inputPrice, outputPrice, fastMultiplier, requestPrice := 0.001, 0.002, 3.0, 0.05
				pricing := ChannelModelPricing{Models: []string{"gpt-5.1"}, BillingMode: BillingModeToken,
					InputPrice: &inputPrice, OutputPrice: &outputPrice, FastMultiplier: &fastMultiplier}
				serviceTier := "priority"
				result := &OpenAIForwardResult{RequestID: "cps_pricing_parity", Model: "gpt-5.1",
					ServiceTier: &serviceTier, Usage: OpenAIUsage{InputTokens: 100, OutputTokens: 50}}
				if test.perRequest {
					pricing.BillingMode, pricing.PerRequestPrice = BillingModePerRequest, &requestPrice
					result.Usage, result.UsageUnavailable = OpenAIUsage{}, cps
				}
				account := cpsWSAccount()
				account.Extra[OpenAICPSEnabledExtraKey] = cps
				group := &Group{ID: 1, Platform: PlatformOpenAI, Hydrated: true,
					RateMultiplier: 0.5, FreeOpenAIFast: test.freeFast, ModelPricing: []ChannelModelPricing{pricing}}
				require.NoError(t, svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
					Result: result, Account: account, User: &User{ID: 200},
					APIKey: &APIKey{ID: 100, GroupID: i64p(1), Group: group},
				}))
				require.Equal(t, 1, billing.calls)
				require.NotNil(t, billing.lastCmd)
				require.NotNil(t, logs.lastLog)
				require.Positive(t, logs.lastLog.ActualCost)
				require.InDelta(t, logs.lastLog.ActualCost, billing.lastCmd.BalanceCost, 1e-12)
				if !cps {
					baseline, baselineCharge = logs.lastLog, billing.lastCmd.BalanceCost
					continue
				}
				require.Equal(t, baseline.TotalCost, logs.lastLog.TotalCost)
				require.Equal(t, baseline.ActualCost, logs.lastLog.ActualCost)
				require.Equal(t, baseline.BillingMode, logs.lastLog.BillingMode)
				require.Equal(t, baselineCharge, billing.lastCmd.BalanceCost)
			}
		})
	}
}
