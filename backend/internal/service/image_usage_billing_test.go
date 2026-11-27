//go:build unit

package service

import (
	"context"
	"math"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestImageMinimumChargeCustomerOnly(t *testing.T) {
	for _, tc := range []struct {
		actual         float64
		count, retries int
		want           float64
	}{
		{0, 1, 0, .01}, {.0002, 2, 0, .02}, {.3, 2, 0, .3}, {0, 0, 0, 0}, {.001, 2, 1, .04},
	} {
		cost := &CostBreakdown{BillingMode: "token", TotalCost: .1, InputCost: .1, ActualCost: tc.actual}
		details := applyImageMinimumCharge(cost, tc.count, tc.retries, .01, nil)
		require.InDelta(t, tc.want, cost.ActualCost, 1e-12)
		require.Equal(t, .1, cost.TotalCost)
		require.Equal(t, .1, cost.InputCost)
		if tc.count > 0 {
			require.InDelta(t, tc.want-tc.actual, details.ImageMinimumChargeAdjustment, 1e-12)
		}
	}
	cost := &CostBreakdown{BillingMode: "image", ActualCost: .005}
	require.Nil(t, applyImageMinimumCharge(cost, 1, 0, .01, nil))
	require.Equal(t, .005, cost.ActualCost)
}

func TestImageMinimumPricingValidationAndClone(t *testing.T) {
	for _, value := range []float64{-1, math.NaN(), math.Inf(1), 1001, .000000001} {
		p := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{"gpt-image-2"}, BillingMode: BillingModeToken, ImageMinimumCharge: &value}
		_, err := normalizeGroupModelPricing(PlatformOpenAI, []ChannelModelPricing{p})
		require.Error(t, err)
	}
	value := .01
	p := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{"gpt-image-2"}, BillingMode: BillingModeToken, ImageMinimumCharge: &value}
	_, err := normalizeGroupModelPricing(PlatformAnthropic, []ChannelModelPricing{p})
	require.Error(t, err, "entry platform cannot enable an OpenAI floor in another group")
	got, err := normalizeGroupModelPricing(PlatformOpenAI, []ChannelModelPricing{p})
	require.NoError(t, err)
	*got[0].ImageMinimumCharge = .02
	require.Equal(t, .01, *p.ImageMinimumCharge)
	require.Error(t, validateChannelConfig([]ChannelModelPricing{p}, nil), "channel persistence has no minimum column")
	require.Error(t, validateAccountStatsPricingRules([]AccountStatsPricingRule{{Pricing: []ChannelModelPricing{p}}}))
	s := &adminServiceImpl{cfg: &config.Config{RunMode: "simple"}}
	require.Error(t, s.validateImageMinimumSettlement([]ChannelModelPricing{p}))
	s.cfg.RunMode = "standard"
	require.Error(t, s.validateImageMinimumSettlement([]ChannelModelPricing{p}), "missing runtime readiness must fail closed")
	s.runtimeBlocker = &OpenAIGatewayService{usageBillingRepo: &mediaSettlementRepo{}}
	require.NoError(t, s.validateImageMinimumSettlement([]ChannelModelPricing{p}))
}

func TestImageMinimumPreservesDiscountSnapshot(t *testing.T) {
	cost := &CostBreakdown{BillingMode: "token", ActualCost: .002, TotalCost: .02}
	standard := &CustomerCostDetails{Version: 2, FreeUltrafast: true, Multiplier: .5, CacheReadCost: .004, TotalCost: .004, ActualCost: .002}
	details := applyImageMinimumCharge(cost, 1, 0, .01, standard)
	require.True(t, details.FreeUltrafast)
	require.Equal(t, .5, details.Multiplier)
	require.Equal(t, .004, details.CacheReadCost)
	require.Equal(t, .01, details.ActualCost)
	require.Equal(t, .002, standard.ActualCost)
}

func TestImageBillingReceiptRequiresCommittedAmount(t *testing.T) {
	r := ImageBillingReceipt{ActualCost: .0201}
	_, err := r.EquivalentTokens()
	require.Error(t, err)
	r.Settled = true
	tokens, err := r.EquivalentTokens()
	require.NoError(t, err)
	require.Equal(t, int64(2010000), tokens)
	r.ActualCost = math.Inf(1)
	_, err = r.EquivalentTokens()
	require.Error(t, err)
}

func TestImageMinimumActualRecordUsagePublishesCanonicalReceipt(t *testing.T) {
	logs := &openAIRecordUsageLogRepoStub{}
	repo := &mediaSettlementRepo{}
	svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, repo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	svc.resolver = NewModelPricingResolver(nil, svc.billingService)
	gid := int64(31)
	minimum := .02
	group := &Group{ID: gid, Platform: PlatformOpenAI, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{{Models: []string{"gpt-image-2"}, BillingMode: BillingModeToken, InputPrice: new(float64), OutputPrice: new(float64), ImageMinimumCharge: &minimum}}}
	key := &APIKey{ID: 20, GroupID: &gid, Group: group, Quota: 100}
	result := &OpenAIForwardResult{RequestID: "image-floor", Model: "gpt-image-2", ImageCount: 2, ImageEndpoint: true}
	receipt := &ImageBillingReceipt{}
	err := svc.RecordUsage(WithImageBillingReceipt(context.Background(), receipt), &OpenAIRecordUsageInput{Result: result, APIKey: key, User: &User{ID: 10}, Account: &Account{ID: 30, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}})
	require.NoError(t, err)
	require.True(t, receipt.Settled)
	require.Equal(t, .04, receipt.ActualCost)
	require.Equal(t, 2, receipt.ImageCount)
	require.Equal(t, .04, repo.lastCmd.BalanceCost)
	require.Equal(t, 0, logs.lastLog.OutputTokens)
	require.Zero(t, logs.lastLog.TotalCost)
	require.Equal(t, .04, logs.lastLog.CustomerCostDetails.ImageMinimumCharge)
}
