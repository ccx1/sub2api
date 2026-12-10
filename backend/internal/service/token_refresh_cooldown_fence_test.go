//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type refreshCooldownWithoutCAS struct {
	AccountRepository
	clears int
}

func (r *refreshCooldownWithoutCAS) ClearTempUnschedulable(context.Context, int64) error {
	r.clears++
	return nil
}

func TestTokenRefreshService_ClearCredentialCooldownWithoutCASPreservesState(t *testing.T) {
	until := time.Now().Add(time.Minute)
	a := &Account{ID: 301, Platform: PlatformGemini, Type: AccountTypeOAuth, TempUnschedulableUntil: &until, TempUnschedulableReason: `{"status_code":401}`}
	repo := &refreshCooldownWithoutCAS{}
	cache := &tempUnschedCacheStub{lastState: &TempUnschedState{StatusCode: 401, UntilUnix: until.Unix()}}
	svc := &TokenRefreshService{accountRepo: repo, tempUnschedCache: cache}
	svc.clearRefreshedCredentialCooldown(context.Background(), a)
	require.Zero(t, repo.clears)
	require.Zero(t, cache.deleteCalls)
	require.NotNil(t, cache.lastState)
}

func TestTokenRefreshService_ClearCredentialCooldownPreservesNewDBState(t *testing.T) {
	until := time.Now().Add(time.Minute)
	old := &Account{ID: 302, Platform: PlatformGemini, Type: AccountTypeOAuth, TempUnschedulableUntil: &until, TempUnschedulableReason: `{"status_code":401}`}
	for _, changed := range []func(*Account){
		func(a *Account) { a.TempUnschedulableReason = `{"status_code":429}` },
		func(a *Account) { a.TempUnschedulableReason = `{"status_code":401,"rule_index":99}` },
		func(a *Account) { later := until.Add(time.Minute); a.TempUnschedulableUntil = &later },
	} {
		current := snapshotOAuthRefreshAccount(old)
		changed(current)
		repo := &tokenRefreshAccountRepo{}
		repo.accountsByID = map[int64]*Account{old.ID: current}
		cache := &tempUnschedCacheStub{lastState: &TempUnschedState{StatusCode: 401, UntilUnix: until.Unix()}}
		(&TokenRefreshService{accountRepo: repo, tempUnschedCache: cache}).clearRefreshedCredentialCooldown(context.Background(), old)
		require.Zero(t, repo.clearTempCalls)
		require.Zero(t, cache.deleteCalls)
		require.NotNil(t, repo.accountsByID[old.ID].TempUnschedulableUntil)
	}
}

type refreshCacheChangedBeforeDelete struct{ tempUnschedCacheStub }

func (c *refreshCacheChangedBeforeDelete) DeleteTempUnschedIfMatch(ctx context.Context, id int64, expected *TempUnschedState) error {
	newer := *c.lastState
	newer.StatusCode = 429
	newer.RuleIndex = 77
	c.lastState = &newer
	return c.tempUnschedCacheStub.DeleteTempUnschedIfMatch(ctx, id, expected)
}
func TestTokenRefreshService_ClearCredentialCooldownPreservesNewCacheAtSameDeadline(t *testing.T) {
	until := time.Now().Add(time.Minute)
	a := &Account{ID: 303, Platform: PlatformGemini, Type: AccountTypeOAuth, TempUnschedulableUntil: &until, TempUnschedulableReason: `{"status_code":401}`}
	repo := &tokenRefreshAccountRepo{}
	repo.accountsByID = map[int64]*Account{a.ID: snapshotOAuthRefreshAccount(a)}
	cache := &refreshCacheChangedBeforeDelete{tempUnschedCacheStub{lastState: &TempUnschedState{StatusCode: 401, UntilUnix: until.Unix()}}}
	(&TokenRefreshService{accountRepo: repo, tempUnschedCache: cache}).clearRefreshedCredentialCooldown(context.Background(), a)
	require.Equal(t, 1, repo.clearTempCalls)
	require.Zero(t, cache.deleteCalls)
	require.Equal(t, 429, cache.lastState.StatusCode)
	require.Equal(t, 77, cache.lastState.RuleIndex)
}
