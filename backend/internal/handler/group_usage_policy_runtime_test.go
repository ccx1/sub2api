//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type runtimeUsagePolicySettings struct {
	service.SettingRepository
	raw string
	err error
}

func (s runtimeUsagePolicySettings) GetValue(context.Context, string) (string, error) {
	return s.raw, s.err
}

type runtimeUsagePolicyRepo struct {
	service.GroupUsagePolicyRepository
	usage service.GroupUsagePolicyUsage
	err   error
}

func (r *runtimeUsagePolicyRepo) Usage(context.Context, int64, int64, time.Time) (service.GroupUsagePolicyUsage, error) {
	return r.usage, r.err
}

func runtimeUsagePolicy(t *testing.T, settingsErr, usageErr error, hidden bool) (*service.GroupUsagePolicyService, *runtimeUsagePolicyRepo) {
	t.Helper()
	old, now := time.Now().UTC().Add(-90*24*time.Hour), time.Now().UTC()
	cfg := service.GroupUsagePolicyConfig{Enabled: true, WindowDays: 7, ThresholdM: 10,
		QualifiedRate: 0.5, IdleDays: 30, EnabledAt: &old}
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	last := now
	if hidden {
		last = old
	}
	repo := &runtimeUsagePolicyRepo{usage: service.GroupUsagePolicyUsage{
		Tokens: 20_000_000, UserCreatedAt: old, LastUsedAt: &last}, err: usageErr}
	policy := service.NewGroupUsagePolicyService(runtimeUsagePolicySettings{raw: string(raw), err: settingsErr}, nil, repo, nil)
	return policy, repo
}

func runtimeUsagePolicyKey() *service.APIKey {
	group := &service.Group{ID: 72, Hydrated: true, Platform: service.PlatformOpenAI,
		SubscriptionType: service.SubscriptionTypeStandard, Status: service.StatusActive, RateMultiplier: 1}
	return &service.APIKey{ID: 5, UserID: 9, Key: "runtime-policy-key", Status: service.StatusActive,
		GroupID: &group.ID, Group: group, User: &service.User{ID: 9, Status: service.StatusActive, Balance: 10}}
}

func TestGroupUsagePolicyWSTurnPreparationFailureDoesNotPublish(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		settingsErr, usageErr error
		hidden                bool
	}{
		{name: "settings error", settingsErr: errors.New("settings unavailable")},
		{name: "usage error", usageErr: errors.New("usage unavailable")},
		{name: "hidden", hidden: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			policy, _ := runtimeUsagePolicy(t, tc.settingsErr, tc.usageErr, tc.hidden)
			conn := runtimeUsagePolicyKey()
			apiKeys := service.NewAPIKeyService(&gatewaySelectionAuthRepo{key: conn}, nil, nil, nil, nil, nil, &config.Config{})
			apiKeys.SetGroupUsagePolicy(policy)
			ctx := context.WithValue(context.Background(), ctxkey.Group, conn.Group)
			var turns openAIWSTurnBillingAPIKeys
			prepared, err := turns.begin(ctx, apiKeys, 2, conn)
			require.Error(t, err)
			if tc.hidden {
				require.ErrorIs(t, err, service.ErrGroupUsageInactive)
			}
			require.Same(t, ctx, prepared)
			require.NotContains(t, turns.keys, 2, "failed preparation must not publish a turn price")
			require.Nil(t, conn.Group.UsageQualifiedRate)
		})
	}
}

func TestGroupUsagePolicyWSTurnPreparedSnapshotIsFrozen(t *testing.T) {
	policy, repo := runtimeUsagePolicy(t, nil, nil, false)
	conn := runtimeUsagePolicyKey()
	apiKeys := service.NewAPIKeyService(&gatewaySelectionAuthRepo{key: conn}, nil, nil, nil, nil, nil, &config.Config{})
	apiKeys.SetGroupUsagePolicy(policy)
	ctx := context.WithValue(context.Background(), ctxkey.Group, conn.Group)
	var turns openAIWSTurnBillingAPIKeys
	prepared, err := turns.begin(ctx, apiKeys, 2, conn)
	require.NoError(t, err)
	key := turns.forTurn(2, conn)
	require.NotSame(t, conn, key)
	require.NotSame(t, conn.Group, key.Group)
	require.Same(t, key.Group, prepared.Value(ctxkey.Group))
	require.NotNil(t, key.Group.UsageQualifiedRate)
	require.Equal(t, 0.5, *key.Group.UsageQualifiedRate)
	require.Nil(t, conn.Group.UsageQualifiedRate, "connection snapshot must remain unchanged")
	repo.usage.Tokens = 0
	require.Equal(t, 0.5, policy.ResolveRate(prepared, conn.UserID, conn.Group.ID, 1), "settlement must use its turn's snapshot")
	_, err = turns.begin(ctx, apiKeys, 3, conn)
	require.NoError(t, err)
	require.Nil(t, turns.forTurn(3, conn).Group.UsageQualifiedRate)
	require.Equal(t, 0.5, *turns.forTurn(2, conn).Group.UsageQualifiedRate, "next turn must not overwrite previous settlement state")
}

func TestGroupUsagePolicyFallbackContextUsesPreparedGroup(t *testing.T) {
	f := newGatewaySelectionFixture(t, gatewaySelectionEndpoints()[0])
	f.fallback.RateMultiplier = 1
	policy, repo := runtimeUsagePolicy(t, nil, nil, false)
	f.h.apiKeyService.SetGroupUsagePolicy(policy)
	state := &gatewaySelectionState{Key: f.key, SourceKey: f.key, Model: "claude-sonnet-4-5",
		PublicModel: "claude-sonnet-4-5", Body: []byte(gatewaySelectionEndpoints()[0].body),
		Protocol: service.ContentModerationProtocolAnthropicMessages}
	require.NoError(t, f.h.prepareGatewaySelection(f.c, state, f.fallback))
	if state.Release != nil {
		defer state.Release()
	}
	ctxGroup, ok := f.c.Request.Context().Value(ctxkey.Group).(*service.Group)
	require.True(t, ok)
	require.Same(t, state.Key.Group, ctxGroup, "forwarding and settlement must use the prepared policy snapshot")
	key, ok := middleware2.GetAPIKeyFromContext(f.c)
	require.True(t, ok)
	require.Same(t, key.Group, ctxGroup)
	require.NotSame(t, f.fallback, ctxGroup)
	require.NotNil(t, ctxGroup.UsageQualifiedRate)
	require.Equal(t, 0.5, *ctxGroup.UsageQualifiedRate)
	repo.usage.Tokens = 0
	require.Equal(t, 0.5, policy.ResolveRate(f.c.Request.Context(), f.key.UserID, f.fallback.ID, 1))
	require.Nil(t, f.source.UsageQualifiedRate)
	require.Nil(t, f.fallback.UsageQualifiedRate)
}
