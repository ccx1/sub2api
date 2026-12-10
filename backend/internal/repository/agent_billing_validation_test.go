//go:build unit

package repository

import (
	"math"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAgentSettlementRejectsMalformedPricingBeforeDecimalConversion(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*service.UsageBillingCommand)
	}{
		{"nan", func(c *service.UsageBillingCommand) { c.AgentPricing.BaseCost = math.NaN() }},
		{"infinity", func(c *service.UsageBillingCommand) { c.AgentPricing.SellMultiplier = math.Inf(1) }},
		{"negative", func(c *service.UsageBillingCommand) { c.AgentPricing.CommissionAmount = -1 }},
		{"self", func(c *service.UsageBillingCommand) { c.AgentPricing.AgentUserID = c.UserID }},
		{"group", func(c *service.UsageBillingCommand) { c.AgentPricing.GroupID++ }},
		{"overcharge", func(c *service.UsageBillingCommand) { c.BalanceCost = 8 }},
		{"bad split", func(c *service.UsageBillingCommand) {
			c.AgentPricing.PurchaseAmount = 5
			c.AgentPricing.CommissionAmount = 2.2
		}},
		{"subscription", func(c *service.UsageBillingCommand) { c.SubscriptionCost = 1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gid := int64(7)
			cmd := &service.UsageBillingCommand{UserID: 11, APIKeyID: 13, BalanceCost: 7.2,
				Usage: &service.UsageLog{UserID: 11, APIKeyID: 13, GroupID: &gid},
				AgentPricing: &service.AgentBillingSnapshot{AgentUserID: 9, GroupID: gid, BaseCost: 8,
					PurchaseMultiplier: .6, SellMultiplier: .9, CustomerCost: 7.2, PurchaseAmount: 4.8, CommissionAmount: 2.4}}
			require.True(t, validAgentSettlement(cmd))
			tc.change(cmd)
			require.False(t, validAgentSettlement(cmd))
		})
	}
}
