//go:build unit

package service

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type exclusiveAdmissionRepo struct {
	*sharedAdmissionRepository
	state    *ExclusiveAccountState
	stateErr error
}

func (r *exclusiveAdmissionRepo) ExclusiveAccountState(context.Context, int64) (*ExclusiveAccountState, error) {
	return r.state, r.stateErr
}

func TestExclusiveAdmissionRechecksRevocationAndDoesNotGateQuality(t *testing.T) {
	ctx, base, resolve := sharedAdmissionFixture()
	owner := int64(7)
	base.group.ExclusiveOwnerUserID = &owner
	base.account.Extra = map[string]any{SharedPoolOwnerKey: owner, SharedPoolEnabledKey: false,
		ExclusiveModeKey: true, ExclusiveActiveKey: true, ExclusiveGroupIDKey: base.group.ID,
		ExclusiveExpiresAtKey: time.Now().Add(time.Hour).Format(time.RFC3339Nano)}
	repo := &exclusiveAdmissionRepo{sharedAdmissionRepository: base, state: &ExclusiveAccountState{
		Active: true, Usable: true, OwnerActive: true, OwnerUserID: owner, GroupID: base.group.ID, WithProxy: true, QualityStatus: "failed"}}
	_, vetoed, reason := sharedPoolAdmissionLatest(ctx, base.account, repo, resolve)
	require.False(t, vetoed, reason)
	base.account.Concurrency = 3
	live := &OpenAIGatewayService{accountRepo: repo}
	liveAccount, err := live.prepareExclusiveLiveAccount(ctx, base.account)
	require.NoError(t, err)
	require.Zero(t, liveAccount.Concurrency)
	require.Equal(t, 3, base.account.Concurrency, "不能修改仓储缓存账号对象")
	repo.state.Active = false
	_, err = live.prepareExclusiveLiveAccount(ctx, base.account)
	require.Error(t, err)
	_, vetoed, _ = sharedPoolAdmissionLatest(ctx, base.account, repo, resolve)
	require.True(t, vetoed, "缓存中仍有效，持久化撤销必须生效")
	repo.state.Active = true
	repo.stateErr = errors.New("state store unavailable")
	_, vetoed, _ = sharedPoolAdmissionLatest(ctx, base.account, repo, resolve)
	require.True(t, vetoed)
	repo.stateErr = nil
	base.group.Status = "inactive"
	_, vetoed, _ = sharedPoolAdmissionLatest(ctx, base.account, repo, resolve)
	require.True(t, vetoed)
}

func TestExclusiveBillingEligibilityAllowsZeroBalanceOnlyForOwner(t *testing.T) {
	owner := int64(7)
	g := &Group{ID: 3, ExclusiveOwnerUserID: &owner}
	key := &APIKey{UserID: owner, Group: g}
	s := &BillingCacheService{}
	require.NoError(t, s.CheckBillingEligibility(context.Background(), &User{ID: owner}, key, g, nil, PlatformOpenAI))
	require.Error(t, s.CheckBillingEligibility(context.Background(), &User{ID: 8}, key, g, nil, PlatformOpenAI))
}

func TestExclusiveCountTokensRejectsUnpurchasedRandomProxyBeforeForward(t *testing.T) {
	ctx, base, _ := sharedAdmissionFixture()
	owner := int64(7)
	base.group.ExclusiveOwnerUserID = &owner
	base.group.Platform, base.account.Platform = PlatformAnthropic, PlatformAnthropic
	base.account.Extra = map[string]any{SharedPoolOwnerKey: owner, ExclusiveModeKey: true,
		ExclusiveActiveKey: true, ExclusiveGroupIDKey: base.group.ID, "proxy_mode": "random",
		ExclusiveExpiresAtKey: time.Now().Add(time.Hour).Format(time.RFC3339Nano)}
	repo := &exclusiveAdmissionRepo{sharedAdmissionRepository: base, state: &ExclusiveAccountState{
		Active: true, Usable: true, OwnerActive: true, OwnerUserID: owner, GroupID: base.group.ID}}
	svc := &GatewayService{accountRepo: repo}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	err := svc.ForwardCountTokens(ctx, c, base.account, &ParsedRequest{Model: "claude-sonnet-4"})
	require.ErrorContains(t, err, "exclusive_proxy_required")
	require.Equal(t, 503, w.Code)
	repo.state.Active = false
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	err = svc.ForwardCountTokens(ctx, c, base.account, &ParsedRequest{Model: "claude-sonnet-4"})
	require.ErrorContains(t, err, "exclusive_unavailable")
	require.Equal(t, 503, w.Code)
}

func TestExclusiveBusinessOwnerAndGroupIsolation(t *testing.T) {
	owner := int64(42)
	g := &Group{ID: 7, ExclusiveOwnerUserID: &owner}
	a := &Account{ID: 1, GroupIDs: []int64{7, 9}, Extra: map[string]any{
		SharedPoolOwnerKey: owner, ExclusiveModeKey: true, ExclusiveActiveKey: true,
		ExclusiveExpiresAtKey: time.Now().Add(time.Hour).Format(time.RFC3339Nano),
		ExclusiveGroupIDKey:   int64(7),
	}}
	ctx := context.WithValue(context.Background(), ctxkey.Group, g)
	ctx = context.WithValue(ctx, ctxkey.UserID, owner)
	require.True(t, ExclusiveBusinessCandidateAllowed(ctx, a))
	require.False(t, ExclusiveBusinessCandidateAllowed(context.WithValue(ctx, ctxkey.UserID, int64(99)), a))
	require.False(t, ExclusiveBusinessCandidateAllowed(context.WithValue(ctx, ctxkey.Group, &Group{ID: 9}), a))
	// 未通过质检不影响本人，普通账号也不能混入私有组。
	a.Extra["quality_admission_status"] = "failed"
	require.True(t, ExclusiveBusinessCandidateAllowed(ctx, a))
	require.False(t, ExclusiveBusinessCandidateAllowed(ctx, &Account{ID: 2, GroupIDs: []int64{7}}))
	a.Extra[ExclusiveExpiresAtKey] = time.Now().Add(-time.Hour).Format(time.RFC3339Nano)
	require.False(t, ExclusiveBusinessCandidateAllowed(ctx, a))
}

func TestExclusiveUsageKeepsKeyLimitsWithoutBalanceOrEarnings(t *testing.T) {
	owner := int64(42)
	key := &APIKey{ID: 3, UserID: owner, Quota: 10, RateLimit5h: 2,
		Group: &Group{ID: 7, ExclusiveOwnerUserID: &owner}}
	a := &Account{ID: 1, Extra: map[string]any{SharedPoolOwnerKey: owner, ExclusiveModeKey: true}}
	log := &UsageLog{ActualCost: 2, TotalCost: 1}
	p := &postUsageBillingParams{User: &User{ID: owner}, APIKey: key, Account: a,
		Cost: &CostBreakdown{ActualCost: 2, TotalCost: 1}}
	cmd := buildUsageBillingCommand("exclusive-test", log, p)
	require.Zero(t, cmd.BalanceCost)
	require.Zero(t, cmd.SubscriptionCost)
	require.Zero(t, cmd.AccountQuotaCost)
	require.Zero(t, cmd.SharedPoolOwnerID)
	require.Equal(t, 2.0, cmd.APIKeyQuotaCost)
	require.Equal(t, 2.0, cmd.APIKeyRateLimitCost)
	require.Zero(t, log.ActualCost)
	require.Equal(t, "exclusive", *log.BillingMode)
}
