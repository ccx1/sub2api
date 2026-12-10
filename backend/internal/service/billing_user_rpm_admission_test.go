package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type billingUserRPMAdmissionCache struct {
	UserRPMCache
	users, groups int
}

func (c *billingUserRPMAdmissionCache) IncrementUserRPM(context.Context, int64) (int, error) {
	c.users++
	return c.users, nil
}

func (c *billingUserRPMAdmissionCache) IncrementUserGroupRPM(context.Context, int64, int64) (int, error) {
	c.groups++
	return c.groups, nil
}

func TestBillingUserRPMAdmissionKeepsTargetGroupGate(t *testing.T) {
	cache := &billingUserRPMAdmissionCache{}
	svc := &BillingCacheService{userRPMCache: cache}
	user := &User{ID: 1, RPMLimit: 1}
	group := &Group{ID: 2, RPMLimit: 1}
	ctx := WithBillingUserRPMAdmission(context.Background(), user.ID)
	require.NoError(t, svc.checkRPM(ctx, user, group))
	require.Zero(t, cache.users)
	require.Equal(t, 1, cache.groups)
	require.ErrorIs(t, svc.checkRPM(ctx, user, group), ErrGroupRPMExceeded)
	require.Zero(t, cache.users, "reusing the user gate must not bypass target group admission")
}

func TestBillingUserRPMAdmissionCannotTransferToAnotherUser(t *testing.T) {
	cache := &billingUserRPMAdmissionCache{}
	svc := &BillingCacheService{userRPMCache: cache}
	user := &User{ID: 1, RPMLimit: 1}
	ctx := WithBillingUserRPMAdmission(context.Background(), 99)
	require.NoError(t, svc.checkRPM(ctx, user, nil))
	require.ErrorIs(t, svc.checkRPM(ctx, user, nil), ErrUserRPMExceeded)
	require.Equal(t, 2, cache.users)
}

func TestBillingUserRPMAdmissionPreservesExplicitGroupOverride(t *testing.T) {
	cache := &billingUserRPMAdmissionCache{}
	svc := &BillingCacheService{userRPMCache: cache}
	zero := 0
	user := &User{ID: 1, RPMLimit: 1, UserGroupRPMOverrideGroupID: 2, UserGroupRPMOverride: &zero}
	ctx := WithBillingUserRPMAdmission(context.Background(), user.ID)
	require.NoError(t, svc.checkRPM(ctx, user, &Group{ID: 2, RPMLimit: 1}))
	require.Zero(t, cache.groups)
	require.Zero(t, cache.users)
}
