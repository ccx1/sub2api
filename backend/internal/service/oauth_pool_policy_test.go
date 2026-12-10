//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOAuthPoolPolicyObservationOwnershipAndRecovery(t *testing.T) {
	now := time.Now().UTC()
	c := DefaultOAuthPoolPolicyConfig()
	c.Enabled = true
	c.ObserveOnly = false
	c.TriggerSeconds = 0
	c.RecoverySeconds = 0
	c.CooldownSeconds = 0
	c.RecoveryAction = "pause"
	c.Revision = "v1"
	c.TargetAccountIDs = []int64{8}
	c.TargetVersions = map[int64]time.Time{8: now}
	a := &Account{ID: 8, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, UpdatedAt: now}
	state := &OAuthPoolState{}
	actions := PlanOAuthPoolCycle(state, c, OAuthPoolObservation{At: now, InventoryOK: true, Total: 1, Available: 0}, []*Account{a})
	require.Len(t, actions, 1)
	require.Equal(t, "open", actions[0].Action)
	// A later manual edit revokes the policy's permission to open this account.
	a.UpdatedAt = now.Add(time.Second)
	require.Empty(t, PlanOAuthPoolCycle(state, c, OAuthPoolObservation{At: now.Add(2 * time.Second), InventoryOK: true, Total: 1}, []*Account{a}))
	a.Schedulable = true
	state.Owned = map[int64]time.Time{8: a.UpdatedAt}
	state.Active = true
	actions = PlanOAuthPoolCycle(state, c, OAuthPoolObservation{At: now.Add(3 * time.Second), InventoryOK: true, Total: 2, Available: 2}, []*Account{a})
	require.Len(t, actions, 1)
	require.Equal(t, "pause", actions[0].Action)
	require.True(t, state.RecoveryReady)
	PlanOAuthPoolCycle(state, c, OAuthPoolObservation{At: now.Add(4 * time.Second), InventoryOK: false}, []*Account{a})
	require.False(t, state.RecoveryReady, "unknown must revoke queued recovery execution")
}

func TestOAuthPoolPolicyConditionsUnknownAndObserveOnly(t *testing.T) {
	c := DefaultOAuthPoolPolicyConfig()
	c.Enabled = true
	c.TargetAccountIDs = []int64{1}
	c.MetricEnabled = true
	c.Combination = "all"
	o := OAuthPoolObservation{At: time.Now(), InventoryOK: true, Total: 1, Available: 0}
	trigger, recovered, known := oauthPoolConditions(c, o)
	require.False(t, trigger)
	require.False(t, recovered)
	require.False(t, known)
	c.Combination = "any"
	trigger, _, known = oauthPoolConditions(c, o)
	require.True(t, trigger)
	require.False(t, known)
	state := &OAuthPoolState{}
	c.TriggerSeconds = 0
	require.Empty(t, PlanOAuthPoolCycle(state, c, o, nil), "observe only must never act")
	for _, bad := range []func(*OAuthPoolPolicyConfig){func(c *OAuthPoolPolicyConfig) { c.Timezone = "Local" }, func(c *OAuthPoolPolicyConfig) { c.TargetAccountIDs = []int64{1, 1} }, func(c *OAuthPoolPolicyConfig) { c.MinimumSamples = 0 }, func(c *OAuthPoolPolicyConfig) { c.RecoveryAvailable = 0 }} {
		copy := c
		bad(&copy)
		require.Error(t, copy.Validate())
	}
}

func TestOAuthStaticProxyPolicyDoesNotRewriteLegacyRouting(t *testing.T) {
	p := DefaultOAuthInitialProxyPolicy()
	p.Enabled = true
	p.ApplyToNew = true
	p.ProxyIDs = []int64{1}
	require.NoError(t, p.Validate())
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{}}
	require.True(t, p.MatchesNew(a))
	require.NoError(t, a.ValidateInitialProxy(), "old accounts preserve direct policy")
	a.Extra[OAuthInitialProxyRequiredExtraKey] = true
	require.ErrorIs(t, a.ValidateInitialProxy(), ErrOAuthInitialProxyUnavailable)
	a.GuardInitialProxy()
	require.NotEmpty(t, a.Proxy.URL())
	require.Contains(t, a.Proxy.URL(), "oauth-static-proxy-required")
	_, required, err := requiredOAuthMaintenanceProxy(context.Background(), a, nil)
	require.True(t, required)
	require.ErrorIs(t, err, ErrOAuthInitialProxyUnavailable)
	p.ApplyToNew = false
	require.False(t, p.MatchesNew(a))
}

func TestOAuthPoolTargetsNeverClaimSharedOrPrivateAccounts(t *testing.T) {
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Extra: map[string]any{}}
	require.True(t, ValidOAuthPoolTarget(a))
	a.Extra[SharedPoolOwnerKey] = int64(9)
	require.False(t, ValidOAuthPoolTarget(a))
	delete(a.Extra, SharedPoolOwnerKey)
	a.Extra[ExclusiveModeKey] = true
	require.False(t, ValidOAuthPoolTarget(a))
}

func TestOAuthPoolPauseRecoveryPermissionDoesNotReschedule(t *testing.T) {
	now := time.Now().UTC()
	c := DefaultOAuthPoolPolicyConfig()
	c.Enabled = true
	c.ObserveOnly = false
	c.Revision = "pause"
	c.TriggerSeconds = 0
	c.RecoverySeconds = 10
	c.CooldownSeconds = 0
	c.RecoveryAction = "pause"
	c.TargetAccountIDs = []int64{8}
	a := &Account{ID: 8, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, UpdatedAt: now}
	state := &OAuthPoolState{Revision: c.Revision, Active: true, Owned: map[int64]time.Time{8: now}}
	observe := func(at time.Time, available int) []OAuthPoolAction {
		return PlanOAuthPoolCycle(state, c, OAuthPoolObservation{At: at, InventoryOK: true, Total: 2, Available: available}, []*Account{a})
	}
	require.Empty(t, observe(now, 2))
	actions := observe(now.Add(10*time.Second), 2)
	require.Len(t, actions, 1)
	require.Equal(t, "pause", actions[0].Action)
	a.Schedulable = false
	a.UpdatedAt = now.Add(10 * time.Second)
	state.Owned[8] = a.UpdatedAt
	state.ResumeAt = map[int64]time.Time{8: now.Add(time.Minute)}
	require.Empty(t, observe(now.Add(20*time.Second), 2))
	require.True(t, state.RecoveryReady)
	require.Empty(t, observe(now.Add(30*time.Second), 2))
	require.True(t, state.RecoveryReady)
	require.Equal(t, now.Add(time.Minute), state.ResumeAt[8], "observation must not postpone an existing pause")
	require.Empty(t, observe(now.Add(60*time.Second), 2))
	require.True(t, state.RecoveryReady, "executor may resume at the existing due time")
	_ = observe(now.Add(61*time.Second), 0)
	require.False(t, state.RecoveryReady, "renewed exhaustion revokes resume permission")
	// A manual change after the policy's pause revokes every subsequent open.
	a.UpdatedAt = now.Add(62 * time.Second)
	require.Empty(t, observe(now.Add(62*time.Second), 0))
}

type latestOAuthMaintenanceProxy struct{}

func (latestOAuthMaintenanceProxy) ResolveOAuthMaintenanceProxy(context.Context, *Account) (string, bool, error) {
	return "", true, ErrOAuthInitialProxyUnavailable
}
func TestOAuthMaintenanceProxyReloadsRequiredPolicyDespiteOldSnapshot(t *testing.T) {
	a := &Account{ID: 8, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{}}
	url, required, err := requiredOAuthMaintenanceProxy(context.Background(), a, latestOAuthMaintenanceProxy{})
	require.Empty(t, url)
	require.True(t, required)
	require.ErrorIs(t, err, ErrOAuthInitialProxyUnavailable)
}
