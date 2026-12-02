//go:build unit

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAtomicBillingUsageIdentityValidation(t *testing.T) {
	cmd := &service.UsageBillingCommand{RequestID: "atomic-identity", UserID: 1, APIKeyID: 2, AccountID: 3}
	require.NoError(t, validateAtomicBillingUsage(cmd), "nil usage retains legacy repository callers")
	for _, field := range []string{"request", "user", "key", "account", "valid"} {
		t.Run(field, func(t *testing.T) {
			usage := &service.UsageLog{RequestID: cmd.RequestID, UserID: 1, APIKeyID: 2, AccountID: 3}
			switch field {
			case "request":
				usage.RequestID = "other"
			case "user":
				usage.UserID++
			case "key":
				usage.APIKeyID++
			case "account":
				usage.AccountID++
			}
			copy := *cmd
			copy.Usage = usage
			err := validateAtomicBillingUsage(&copy)
			if field == "valid" {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, service.ErrUsageBillingRequestConflict)
			}
		})
	}
}

func TestAtomicBillingUsageSLAFlagAppendsWithoutShiftingLegacyArguments(t *testing.T) {
	legacy := prepareUsageLogInsert(&service.UsageLog{})
	excluded := prepareUsageLogInsert(&service.UsageLog{SLAExcluded: true})
	require.Len(t, excluded.args, 66)
	require.Equal(t, "boolean", usageLogInsertArgTypes[65])
	require.Equal(t, false, legacy.args[65])
	require.Equal(t, true, excluded.args[65])
}
