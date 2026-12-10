//go:build unit

package service

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBalanceNotifyNewDeductionAlertsAgainAndReplayIsDeduplicated(t *testing.T) {
	svc, _, mail, user := balanceRejectionFixture(t)
	for i, key := range []string{"1:req-1", "1:req-1", "1:req-2"} {
		if i > 0 {
			expireBalanceCooldown(svc, user.ID)
		}
		svc.CheckBalanceAfterDeductionWithKey(context.Background(), user, 11, 2, key)
		waitBalanceIdle(t, svc)
		want := int32(1)
		if i == 2 {
			want = 2
		}
		require.Equal(t, want, mail.calls.Load())
	}
}

func TestBalanceNotifyDeductionKey(t *testing.T) {
	require.Equal(t, "42:req-1", balanceNotifyDeductionKey(42, "req-1"))
	require.Equal(t, "42:req-1", balanceNotifyDeductionKey(42, "  req-1  "))
	require.Empty(t, balanceNotifyDeductionKey(42, "   "))
}

func TestBalanceLowReminderKeyIsStablePerDeduction(t *testing.T) {
	first := balanceLowReminderKey("42:req-1")
	require.NotEmpty(t, first)
	require.True(t, strings.HasPrefix(first, "deduction:"))
	require.Equal(t, first, balanceLowReminderKey("42:req-1"))
	require.NotEqual(t, first, balanceLowReminderKey("42:req-2"), "another deduction must alert again")
	require.NotEqual(t, first, balanceLowReminderKey("43:req-1"), "the same request id under another key must not dedup")
}

func TestBalanceLowReminderKeyFallsBackToUTCDate(t *testing.T) {
	require.Regexp(t, `^\d{4}-\d{2}-\d{2}$`, balanceLowReminderKey(""))
}

func TestBalanceLowDeliveryKeyScopesDedupToTheDeduction(t *testing.T) {
	deliveryKey := func(deduction string) string {
		return notificationEmailDeliveryKey(
			NotificationEmailEventBalanceLow,
			"balance_low",
			"7",
			"user@example.com",
			balanceLowReminderKey(deduction),
		)
	}

	first := deliveryKey("42:req-1")
	require.NotEmpty(t, first)
	require.Equal(t, first, deliveryKey("42:req-1"), "replaying the same deduction must hit the same delivery record")
	require.NotEqual(t, first, deliveryKey("42:req-2"), "a new crossing on the same day must send again")
}
