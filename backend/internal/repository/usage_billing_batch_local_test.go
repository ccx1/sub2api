//go:build unit

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUsageBillingBatchRejectsSharedPoolSettlement(t *testing.T) {
	cmd := &service.UsageBillingCommand{RequestID: "shared-fixture", UserID: 1, SharedPoolOwnerID: 2}
	_, err := validateUsageBillingBatch([]*service.UsageBillingCommand{cmd})
	require.ErrorIs(t, err, errUsageBillingBatchSharedPool)
}

func TestUsageBillingBatchRetainsOrdinarySettlement(t *testing.T) {
	cmd := &service.UsageBillingCommand{RequestID: "ordinary-fixture", UserID: 1, APIKeyID: 2, BalanceCost: 0.000078125}
	userID, err := validateUsageBillingBatch([]*service.UsageBillingCommand{cmd})
	require.NoError(t, err)
	require.Equal(t, int64(1), userID)
	require.Equal(t, 0.00007813, cmd.BalanceCost)
	require.NotEmpty(t, cmd.RequestFingerprint)
}
