//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

type usagePolicySettings struct {
	SettingRepository
	values map[string]string
}

func (s *usagePolicySettings) GetValue(_ context.Context, key string) (string, error) {
	if raw, ok := s.values[key]; ok {
		return raw, nil
	}
	return "", ErrSettingNotFound
}

func (s *usagePolicySettings) Set(_ context.Context, key, value string) error {
	s.values[key] = value
	return nil
}

type usagePolicyMemory struct {
	GroupUsagePolicyRepository
	usages       map[int64]GroupUsagePolicyUsage
	windowTokens int64
	from, to     time.Time
	saves, reads int
	err          error
}

func (r *usagePolicyMemory) Usage(_ context.Context, userID, _ int64, _ time.Time) (GroupUsagePolicyUsage, error) {
	r.reads++
	return r.usages[userID], r.err
}

func (r *usagePolicyMemory) WindowTokens(_ context.Context, _, _ int64, from, to time.Time) (int64, error) {
	r.from, r.to = from, to
	return r.windowTokens, r.err
}

func (r *usagePolicyMemory) SaveAssessment(_ context.Context, userID, _ int64, deadline time.Time, passed bool) error {
	r.saves++
	u := r.usages[userID]
	u.AssessedDeadline, u.AssessmentPassed = &deadline, &passed
	r.usages[userID] = u
	return r.err
}

func (r *usagePolicyMemory) Restore(_ context.Context, userID, _ int64, at time.Time) error {
	u := r.usages[userID]
	u.RestoredAt, u.AssessedDeadline, u.AssessmentPassed = &at, nil, nil
	r.usages[userID] = u
	return r.err
}

func policyFixture(t *testing.T, cfg GroupUsagePolicyConfig) (*GroupUsagePolicyService, *usagePolicyMemory) {
	t.Helper()
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	repo := &usagePolicyMemory{usages: map[int64]GroupUsagePolicyUsage{}}
	settings := &usagePolicySettings{values: map[string]string{groupUsagePolicySettingKey(7): string(raw)}}
	return NewGroupUsagePolicyService(settings, nil, repo, nil), repo
}

func TestGroupUsagePolicyEvaluation(t *testing.T) {
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	enabled := now.Add(-30 * 24 * time.Hour)
	cfg := GroupUsagePolicyConfig{Enabled: true, EnabledAt: &enabled, WindowDays: 7,
		ThresholdM: 1.5, QualifiedRate: 0.5, IdleDays: 10, AssessmentDays: 30}
	for _, tc := range []struct {
		name      string
		tokens    int64
		before    bool
		qualified bool
		rate      float64
	}{
		{"below", 1499999, false, false, 1}, {"at", 1500000, false, true, 0.5},
		{"above", 1500001, false, true, 0.5}, {"assessment grace", 0, true, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at := now
			if tc.before {
				at = at.Add(-time.Nanosecond)
			}
			state := evaluateGroupUsagePolicy(cfg, GroupUsagePolicyUsage{Tokens: tc.tokens, UserCreatedAt: enabled.Add(-time.Hour)}, 1, at)
			require.Equal(t, tc.qualified, state.Qualified)
			require.Equal(t, tc.rate, state.RateMultiplier)
			require.Equal(t, tc.before, state.InAssessment)
			if tc.before {
				require.False(t, state.Hidden)
			}
		})
	}
	state := evaluateGroupUsagePolicy(cfg, GroupUsagePolicyUsage{Tokens: 2000000, UserCreatedAt: enabled}, 0.2, now)
	require.Equal(t, 0.2, state.RateMultiplier, "discount must not increase an existing lower user rate")
	zero := 0
	state = evaluateGroupUsagePolicy(cfg, GroupUsagePolicyUsage{UserCreatedAt: enabled, AssessmentDays: &zero}, 1, now)
	require.Nil(t, state.AssessmentDeadline)
	require.True(t, state.Hidden)
	restored := now.Add(-time.Hour)
	state = evaluateGroupUsagePolicy(cfg, GroupUsagePolicyUsage{UserCreatedAt: enabled, RestoredAt: &restored}, 1, now)
	require.True(t, state.InAssessment)
	require.False(t, state.Hidden)
}

func TestGroupUsagePolicyAssessmentUsesDeadlineWindowAndPersistsResult(t *testing.T) {
	enabled := time.Now().UTC().Truncate(time.Microsecond).Add(-60 * 24 * time.Hour)
	cfg := DefaultGroupUsagePolicyConfig()
	cfg.Enabled, cfg.EnabledAt, cfg.WindowDays, cfg.ThresholdM, cfg.IdleDays = true, &enabled, 7, 1, 0
	for _, passed := range []bool{true, false} {
		t.Run(map[bool]string{true: "pass", false: "fail"}[passed], func(t *testing.T) {
			svc, repo := policyFixture(t, cfg)
			repo.usages[1] = GroupUsagePolicyUsage{UserCreatedAt: enabled, Tokens: 2_000_000}
			if passed {
				repo.windowTokens = 1_000_000
			}
			state, err := svc.State(context.Background(), 1, 7, 1)
			require.NoError(t, err)
			require.Equal(t, enabled.Add(30*24*time.Hour), repo.to)
			require.Equal(t, repo.to.Add(-7*24*time.Hour), repo.from)
			require.Equal(t, passed, *state.AssessmentPassed)
			require.Equal(t, !passed, state.Hidden)
			require.True(t, state.Qualified, "current discount eligibility is separate from historical assessment")
			repo.windowTokens = 5_000_000
			state, err = svc.State(context.Background(), 1, 7, 1)
			require.NoError(t, err)
			require.Equal(t, 1, repo.saves)
			require.Equal(t, !passed, state.Hidden)
		})
	}
}

func TestGroupUsagePolicyPerUserDurationAndDependencyFailure(t *testing.T) {
	enabled := time.Now().UTC().Add(-15 * 24 * time.Hour)
	cfg := DefaultGroupUsagePolicyConfig()
	cfg.Enabled, cfg.EnabledAt, cfg.AssessmentDays, cfg.IdleDays = true, &enabled, 10, 0
	svc, repo := policyFixture(t, cfg)
	longer := 20
	repo.usages[1] = GroupUsagePolicyUsage{UserCreatedAt: enabled, AssessmentDays: &longer}
	repo.usages[2] = GroupUsagePolicyUsage{UserCreatedAt: enabled}
	first, err := svc.State(context.Background(), 1, 7, 1)
	require.NoError(t, err)
	require.True(t, first.InAssessment)
	second, err := svc.State(context.Background(), 2, 7, 1)
	require.NoError(t, err)
	require.True(t, second.Hidden)
	repo.err = errors.New("database unavailable")
	_, err = svc.State(context.Background(), 1, 7, 1)
	require.ErrorIs(t, err, repo.err, "unavailable data must not become zero usage")
}

func TestGroupUsagePolicyRequestSnapshotSurvivesThresholdChanges(t *testing.T) {
	enabled := time.Now().UTC()
	cfg := DefaultGroupUsagePolicyConfig()
	cfg.Enabled, cfg.EnabledAt, cfg.ThresholdM = true, &enabled, 1
	svc, repo := policyFixture(t, cfg)
	repo.usages[1] = GroupUsagePolicyUsage{UserCreatedAt: enabled, Tokens: 1_000_000}
	api := &APIKeyService{groupUsagePolicy: svc}
	original := &Group{ID: 7, RateMultiplier: 1}
	key := &APIKey{UserID: 1, Group: original}
	require.NoError(t, api.PrepareGroupUsagePolicy(context.Background(), key))
	require.Nil(t, original.UsageQualifiedRate)
	repo.usages[1] = GroupUsagePolicyUsage{UserCreatedAt: enabled}
	ctx := context.WithValue(context.Background(), ctxkey.Group, key.Group)
	require.Equal(t, 0.5, svc.ResolveRate(ctx, 1, 7, 1))
	require.Equal(t, 1.0, svc.ResolveRate(context.Background(), 1, 7, 1))
	require.Equal(t, 0.2, svc.ResolveRate(ctx, 1, 7, 0.2))
}

func TestGroupUsagePolicyVisibilityAndBindGate(t *testing.T) {
	enabled := time.Now().UTC().Add(-60 * 24 * time.Hour)
	cfg := DefaultGroupUsagePolicyConfig()
	cfg.Enabled, cfg.EnabledAt, cfg.AssessmentDays, cfg.IdleDays = true, &enabled, 0, 5
	svc, repo := policyFixture(t, cfg)
	repo.usages[1] = GroupUsagePolicyUsage{UserCreatedAt: enabled}
	api := &APIKeyService{groupUsagePolicy: svc}
	group := Group{ID: 7, RateMultiplier: 1}
	require.False(t, api.canUserBindGroup(context.Background(), &User{ID: 1}, &group))
	groups, err := api.filterUsagePolicyGroups(context.Background(), 1, []Group{group, {ID: 8, RateMultiplier: 1}})
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Equal(t, int64(8), groups[0].ID)
	_, err = api.CheckGroupUsagePolicy(context.Background(), 1, &group)
	require.ErrorIs(t, err, ErrGroupUsageInactive)
}
