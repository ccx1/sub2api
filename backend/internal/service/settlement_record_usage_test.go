//go:build unit

package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type settlementRecordRepo struct {
	UsageBillingRepository
	command        *UsageBillingCommand
	missingReceipt bool
}

func (r *settlementRecordRepo) Apply(_ context.Context, command *UsageBillingCommand) (*UsageBillingApplyResult, error) {
	r.command = command
	result := &UsageBillingApplyResult{Applied: true}
	if !r.missingReceipt {
		result.SettlementReceipt = append(json.RawMessage(nil), command.SettlementReceipt...)
	}
	return result, nil
}

func TestSettlementRecordUsageProbeMinimumPreservesObservedCosts(t *testing.T) {
	logs := &openAIRecordUsageLogRepoStub{inserted: true}
	ledger := &settlementRecordRepo{}
	svc := newGatewayRecordUsageServiceWithBillingRepoForTest(logs, ledger, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{})
	svc.resolver = NewModelPricingResolver(nil, svc.billingService)
	groupID := int64(77)
	inputPrice, outputPrice := 0.000001, 0.000002
	key := &APIKey{ID: 10, GroupID: &groupID, Group: &Group{ID: groupID, Platform: PlatformAnthropic,
		Status: StatusActive, Hydrated: true, RateMultiplier: 1.25,
		ModelPricing: []ChannelModelPricing{{Models: []string{"claude-sonnet-4-5"}, BillingMode: BillingModeToken,
			InputPrice: &inputPrice, OutputPrice: &outputPrice}}}}
	account := &Account{ID: 30, Platform: PlatformAnthropic, Type: AccountTypeAPIKey,
		Extra: map[string]any{AccountProbePenaltyExtraKey: map[string]any{"enabled": true, "minimum_charge": 0.5}}}
	result := &ForwardResult{RequestID: "probe-min-record", Model: "claude-sonnet-4-5", Duration: time.Second,
		ProbePenaltyEligible: true, Usage: ClaudeUsage{InputTokens: 100, OutputTokens: 10}}
	ctx := WithProbePenaltyResult(context.Background(), result)
	require.NoError(t, svc.RecordUsage(ctx, &RecordUsageInput{Result: result, APIKey: key, User: &User{ID: 20}, Account: account}))
	require.NotNil(t, ledger.command)
	require.InDelta(t, 0.5, ledger.command.BalanceCost, 1e-12)
	require.Equal(t, 100, ledger.command.InputTokens)
	require.Equal(t, 10, ledger.command.OutputTokens)
	require.InDelta(t, 0.00012, logs.lastLog.TotalCost, 1e-12)
	require.Equal(t, 10, logs.lastLog.OutputTokens)
	require.Equal(t, 10, result.Usage.OutputTokens)
	require.NotNil(t, result.ProbePenalty)
	require.InDelta(t, 0.5, result.ProbePenalty.ActualCost, 1e-12)
	require.Greater(t, result.ProbePenalty.BillingOutputTokens, result.Usage.OutputTokens)
	require.NotNil(t, logs.lastLog.CustomerCostDetails)
	require.JSONEq(t, string(ledger.command.SettlementReceipt), string(mustMarshalSettlementReceipt(t, usageSettlementReceipt{Version: 1, Probe: result.ProbePenalty})))
}

func mustMarshalSettlementReceipt(t *testing.T, value usageSettlementReceipt) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(value)
	require.NoError(t, err)
	return encoded
}

func TestSettlementReceiptPublishesQuantizedLedgerAmountOnly(t *testing.T) {
	sink := &ImageBillingReceipt{}
	ctx := WithImageBillingReceipt(context.Background(), sink)
	cmd := &UsageBillingCommand{}
	log := &UsageLog{ActualCost: 0.000078125, ImageCount: 2}
	required, err := prepareUsageSettlementReceipt(ctx, cmd, log)
	require.NoError(t, err)
	require.True(t, required)
	require.False(t, sink.Settled, "preparing a quote is not a committed charge")
	require.Error(t, publishUsageSettlementReceipt(ctx, nil))
	require.False(t, sink.Settled)
	require.NoError(t, publishUsageSettlementReceipt(ctx, cmd.SettlementReceipt))
	require.True(t, sink.Settled)
	require.Equal(t, QuantizeUsageBillingAmount(log.ActualCost), sink.ActualCost)
	units, err := sink.EquivalentTokens()
	require.NoError(t, err)
	require.Equal(t, int64(7813), units)
}

func TestSettlementProbeMinimumOnlyAppliesToTokenBilling(t *testing.T) {
	cost := &CostBreakdown{BillingMode: string(BillingModePerRequest), TotalCost: 0.1, ActualCost: 0.1}
	result := &ForwardResult{ProbePenaltyEligible: true}
	account := &Account{Platform: PlatformAnthropic, Extra: map[string]any{
		AccountProbePenaltyExtraKey: map[string]any{"enabled": true, "minimum_charge": 0.5},
	}}
	err := (&GatewayService{}).applyProbePenaltyBilling(context.Background(), probePenaltyBillingInput{
		Result: result, Account: account, Cost: cost,
	})
	require.NoError(t, err)
	require.Equal(t, 0.1, cost.ActualCost)
	require.Nil(t, result.ProbePenalty)
}
