package dto

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUsageLogFromServiceHidesClaudeRecoveryPlatformCost(t *testing.T) {
	log := &service.UsageLog{ActualCost: .5, CustomerCostDetails: &service.CustomerCostDetails{
		ActualCost: .5, ClaudeRecovery: &service.ClaudeRecoveryCostReceipt{PlatformCost: .2},
	}}
	user := UsageLogFromService(log)
	admin := UsageLogFromServiceAdmin(log)
	require.Equal(t, .5, user.ActualCost)
	require.Equal(t, .5, user.CustomerCostDetails.ActualCost)
	require.Nil(t, user.CustomerCostDetails.ClaudeRecovery)
	require.NotSame(t, log.CustomerCostDetails, user.CustomerCostDetails)
	require.Same(t, log.CustomerCostDetails, admin.CustomerCostDetails)
	publicJSON, err := json.Marshal(user)
	require.NoError(t, err)
	require.NotContains(t, string(publicJSON), "claude_recovery")
	require.NotContains(t, string(publicJSON), "platform_cost")
	privateJSON, err := json.Marshal(admin)
	require.NoError(t, err)
	require.Contains(t, string(privateJSON), "platform_cost")
	require.Equal(t, .2, log.CustomerCostDetails.ClaudeRecovery.PlatformCost)
}
