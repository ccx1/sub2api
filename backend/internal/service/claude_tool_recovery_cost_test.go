//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestClaudeToolRecoveryBillingChargesFinalAttemptOnly(t *testing.T) {
	for _, noFinal := range []bool{false, true} {
		t.Run(map[bool]string{false: "final_usage", true: "retry_without_usage"}[noFinal], func(t *testing.T) {
			logs := &openAIRecordUsageLogRepoStub{inserted: true}
			users := &openAIRecordUsageUserRepoStub{}
			svc := newGatewayRecordUsageServiceForTest(logs, users, &openAIRecordUsageSubRepoStub{})
			key := &APIKey{ID: 501, Quota: 100}
			account := &Account{ID: 701, Platform: PlatformAnthropic, Type: AccountTypeAPIKey}
			result := &ForwardResult{RequestID: "claude-recovery-billing", Model: "claude-sonnet-4", Duration: time.Second,
				Usage: ClaudeUsage{InputTokens: 11, OutputTokens: 23}, ClaudeRecoveryAttempts: []ClaudeRecoveryAttempt{{Usage: ClaudeUsage{InputTokens: 11, OutputTokens: 2935}}}, ClaudeRecoveryNoFinalUsage: noFinal}
			if noFinal {
				result.Usage = ClaudeUsage{}
			}
			finalCopy := *result
			finalCopy.ClaudeRecoveryAttempts = nil
			finalCost := svc.calculateRecordUsageCost(context.Background(), &finalCopy, key, result.Model, 1.1, 1.1, time.Now())
			err := svc.RecordUsage(context.Background(), &RecordUsageInput{Result: result, APIKey: key, User: &User{ID: 601}, Account: account})
			require.NoError(t, err)
			require.NotNil(t, logs.lastLog)
			receipt := logs.lastLog.CustomerCostDetails.ClaudeRecovery
			require.NotNil(t, receipt)
			require.Len(t, receipt.Attempts, 1)
			require.Greater(t, receipt.PlatformCost, 0.0)
			require.NotNil(t, logs.lastLog.AccountStatsCost)
			if noFinal {
				require.Zero(t, logs.lastLog.ActualCost)
				require.Zero(t, users.lastAmount)
				require.InDelta(t, receipt.PlatformCost, *logs.lastLog.AccountStatsCost, 1e-12)
			} else {
				require.InDelta(t, finalCost.ActualCost, logs.lastLog.ActualCost, 1e-12)
				require.InDelta(t, finalCost.ActualCost, users.lastAmount, 1e-12)
				require.Greater(t, *logs.lastLog.AccountStatsCost, logs.lastLog.TotalCost)
			}
		})
	}
}
