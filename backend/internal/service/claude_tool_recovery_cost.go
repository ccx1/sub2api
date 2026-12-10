package service

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
)

const claudeDiscardedAttemptsKey = "claude_tool_recovery_discarded_attempts"

// ClaudeRecoveryAttempt 仅保留丢弃尝试的计量，不保存工具正文、参数或凭据。
type ClaudeRecoveryAttempt struct {
	Usage ClaudeUsage `json:"usage"`
}

type ClaudeRecoveryCostReceipt struct {
	PlatformCost float64                 `json:"platform_cost"`
	Attempts     []ClaudeRecoveryAttempt `json:"attempts"`
}

func rememberClaudeDiscardedAttempt(c *gin.Context, usage ClaudeUsage) {
	if c == nil {
		return
	}
	value, _ := c.Get(claudeDiscardedAttemptsKey)
	attempts, _ := value.([]ClaudeRecoveryAttempt)
	if len(attempts) == 0 {
		c.Set(claudeDiscardedAttemptsKey, []ClaudeRecoveryAttempt{{Usage: usage}})
	}
}

func attachClaudeRecoveryAttempts(c *gin.Context, result *ForwardResult) {
	if c == nil || result == nil {
		return
	}
	value, _ := c.Get(claudeDiscardedAttemptsKey)
	attempts, _ := value.([]ClaudeRecoveryAttempt)
	result.ClaudeRecoveryAttempts = append([]ClaudeRecoveryAttempt(nil), attempts...)
	if c.GetBool("claude_tool_recovery_no_final_usage") {
		result.ClaudeRecoveryNoFinalUsage = true
		result.Usage = ClaudeUsage{}
	}
}

// 客户费用继续使用最终尝试；失败尝试只加入平台的上游成本统计。
func (s *GatewayService) applyClaudeRecoveryAttemptCosts(ctx context.Context, log *UsageLog, result *ForwardResult, key *APIKey, account *Account, pricingAt time.Time) {
	if log == nil || result == nil || key == nil || account == nil || len(result.ClaudeRecoveryAttempts) == 0 {
		return
	}
	receipt := &ClaudeRecoveryCostReceipt{Attempts: append([]ClaudeRecoveryAttempt(nil), result.ClaudeRecoveryAttempts...)}
	model := result.UpstreamModel
	if model == "" {
		model = result.Model
	}
	for _, attempt := range receipt.Attempts {
		copy := *result
		copy.Usage, copy.ClaudeRecoveryAttempts = attempt.Usage, nil
		copy.ClaudeRecoveryNoFinalUsage = false
		cost := s.calculateRecordUsageCost(ctx, &copy, key, model, 1, 1, pricingAt)
		if cost == nil {
			continue
		}
		amount := cost.TotalCost * account.BillingRateMultiplier()
		if key.GroupID != nil {
			probe := &UsageLog{AccountRateMultiplier: log.AccountRateMultiplier, ServiceTier: log.ServiceTier}
			applyAccountStatsCost(ctx, probe, s.channelService, s.billingService, account.ID, *key.GroupID, model, result.Model, attempt.Usage.billingUsageTokens(), cost.TotalCost, pricingAt, true, result.upstreamPriceFactor())
			if probe.AccountStatsCost != nil {
				amount = *probe.AccountStatsCost
			}
		}
		receipt.PlatformCost += amount
	}
	base := log.TotalCost * account.BillingRateMultiplier()
	if log.AccountStatsCost != nil {
		base = *log.AccountStatsCost
	}
	total := base + receipt.PlatformCost
	log.AccountStatsCost = &total
	if log.CustomerCostDetails == nil {
		log.CustomerCostDetails = &CustomerCostDetails{Version: 5, InputCost: log.InputCost, OutputCost: log.OutputCost, CacheCreationCost: log.CacheCreationCost, CacheReadCost: log.CacheReadCost, TotalCost: log.TotalCost, ActualCost: log.ActualCost, Multiplier: log.RateMultiplier}
	}
	log.CustomerCostDetails.ClaudeRecovery = receipt
}
