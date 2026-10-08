//go:build unit

package repository

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestExclusiveCodeStatusAndAdjustment(t *testing.T) {
	now := time.Now()
	past, future := now.Add(-time.Hour), now.Add(time.Hour)
	code := service.ExclusiveCode{MaxActivations: 3, UsedActivations: 2, ServiceStartedAt: &past, ServiceExpiresAt: &future, ExpiresAt: &past, ValidityDays: 30}
	require.Equal(t, "active", exclusiveCodeStatus(&code, now), "首次启用后不再使用兑换截止时间")
	require.NoError(t, applyExclusiveAdjustment(&code, service.ExclusiveCodeAdjustment{VoidRemaining: true}))
	require.Equal(t, "used", exclusiveCodeStatus(&code, now))
	value := 5
	require.NoError(t, applyExclusiveAdjustment(&code, service.ExclusiveCodeAdjustment{MaxActivations: &value}))
	require.Equal(t, "active", exclusiveCodeStatus(&code, now))
	value = 1
	require.Error(t, applyExclusiveAdjustment(&code, service.ExclusiveCodeAdjustment{MaxActivations: &value}))
	days := 60
	require.Error(t, applyExclusiveAdjustment(&code, service.ExclusiveCodeAdjustment{ValidityDays: &days}))
	code.ServiceExpiresAt = &past
	code.Disabled = true
	require.Equal(t, "disabled", exclusiveCodeStatus(&code, now))
	code.Disabled = false
	require.Equal(t, "expired", exclusiveCodeStatus(&code, now))
	unused := &service.ExclusiveCode{MaxActivations: 3}
	require.NoError(t, applyExclusiveAdjustment(unused, service.ExclusiveCodeAdjustment{VoidRemaining: true}))
	require.Zero(t, unused.MaxActivations)
	require.Equal(t, "used", exclusiveCodeStatus(unused, now))
}
