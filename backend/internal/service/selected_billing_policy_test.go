//go:build unit

package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSelectedBillingPoliciesKeepCustomerAndUpstreamCostsSeparate(t *testing.T) {
	pricingAt := time.Date(2027, time.March, 1, 8, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, tier                         string
		freeFast, freeUltra, chargeRetries bool
		retries                            int
		customer, upstream                 float64
	}{
		{"default ultra", "ultrafast", false, false, false, 2, 6, 6},
		{"free fast excludes ultra", "ultrafast", true, false, false, 2, 6, 6},
		{"free ultra", "ultrafast", false, true, false, 2, 1, 6},
		{"free ultra excludes fast", "priority", false, true, false, 0, 2, 2},
		{"both policies", "priority", true, true, false, 0, 1, 2},
		{"opt in retry charge", "ultrafast", false, false, true, 2, 18, 18},
		{"retry plus discount", "ultrafast", false, true, true, 2, 3, 18},
		{"negative counter ignored", "ultrafast", false, true, true, -1, 1, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &openAIRecordUsageLogRepoStub{inserted: true}
			svc := newOpenAIRecordUsageServiceForTest(repo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
			svc.resolver = NewModelPricingResolver(nil, svc.billingService)
			in, out := .001, .002
			group := &Group{ID: 77, Platform: PlatformOpenAI, Hydrated: true, RateMultiplier: .5, FreeOpenAIFast: tc.freeFast, FreeOpenAIUltrafast: tc.freeUltra, BillOpenAIHeaderTimeoutRetries: tc.chargeRetries,
				ModelPricing: []ChannelModelPricing{{Models: []string{"gpt-6.2-sol"}, BillingMode: BillingModeToken, InputPrice: &in, OutputPrice: &out}}}
			err := svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
				Result: &OpenAIForwardResult{RequestID: "synthetic-" + tc.name, Model: "gpt-6.2-sol", ServiceTier: &tc.tier, HeaderTimeoutRetries: tc.retries, Usage: OpenAIUsage{InputTokens: 100, OutputTokens: 50}, Duration: time.Second},
				APIKey: &APIKey{ID: 1020, GroupID: &group.ID, Group: group}, User: &User{ID: 2020}, Account: &Account{ID: 3020, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}, PricingAt: pricingAt})
			require.NoError(t, err)
			log := repo.lastLog
			require.NotNil(t, log)
			require.InDelta(t, .2*tc.upstream, log.TotalCost, 1e-12)
			require.Equal(t, QuantizeUsageBillingAmount(.2*tc.customer*.5), QuantizeUsageBillingAmount(log.ActualCost))
			wantsSnapshot := tc.freeFast && tc.tier == "priority" || tc.freeUltra && tc.tier == "ultrafast" || tc.chargeRetries && tc.retries > 0
			if !wantsSnapshot {
				require.Nil(t, log.CustomerCostDetails)
				return
			}
			require.NotNil(t, log.CustomerCostDetails)
			if tc.chargeRetries && tc.retries > 0 {
				require.Equal(t, tc.retries, log.CustomerCostDetails.HeaderTimeoutRetries)
				require.Equal(t, float64(1+tc.retries), log.CustomerCostDetails.RetryFactor)
			}
			before, err := json.Marshal(log.CustomerCostDetails)
			require.NoError(t, err)
			group.FreeOpenAIUltrafast = false
			group.RateMultiplier = 9
			after, err := json.Marshal(log.CustomerCostDetails)
			require.NoError(t, err)
			require.JSONEq(t, string(before), string(after))
			require.InDelta(t, .2*tc.customer, log.CustomerCostDetails.TotalCost, 1e-12)
		})
	}
}
