//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type atomicBillingTestRepo struct {
	UsageBillingRepository
	apply func(*UsageBillingCommand) (*UsageBillingApplyResult, error)
}

func (s *atomicBillingTestRepo) AtomicUsageBilling() bool { return true }
func (s *atomicBillingTestRepo) Apply(_ context.Context, cmd *UsageBillingCommand) (*UsageBillingApplyResult, error) {
	return s.apply(cmd)
}

type atomicBillingLogSink struct {
	UsageLogRepository
	writes, timings int
}

func (s *atomicBillingLogSink) Create(context.Context, *UsageLog) (bool, error) {
	s.writes++
	return true, nil
}
func (s *atomicBillingLogSink) RecordRequestTiming(context.Context, string, int64) { s.timings++ }

type atomicBillingAuthSink struct {
	apiKeyQuotaUpdaterStub
	invalidations int
}

func (s *atomicBillingAuthSink) InvalidateAuthCacheByKey(context.Context, string) { s.invalidations++ }

func TestAtomicBillingServiceCanonicalReplayAndFailureNeverWriteOutsideTransaction(t *testing.T) {
	for _, scenario := range []string{"new", "replay", "error", "missing_canonical"} {
		t.Run(scenario, func(t *testing.T) {
			usage := &UsageLog{RequestID: "atomic-service", UserID: 1, APIKeyID: 2, AccountID: 3, ActualCost: 9}
			auth := &atomicBillingAuthSink{}
			p := &postUsageBillingParams{Cost: &CostBreakdown{ActualCost: 0.25}, User: &User{ID: 1},
				APIKey: &APIKey{ID: 2, Key: "fixture-key", RateLimit5h: 1}, Account: &Account{ID: 3},
				APIKeyService: auth, SimpleModeKeyRateLimitOnly: true}
			repo := &atomicBillingTestRepo{apply: func(cmd *UsageBillingCommand) (*UsageBillingApplyResult, error) {
				require.Same(t, usage, cmd.Usage)
				if scenario == "error" {
					return nil, errors.New("transaction failed")
				}
				result := &UsageBillingApplyResult{Applied: scenario == "new"}
				if scenario != "missing_canonical" {
					canonical := *usage
					canonical.ID, canonical.ActualCost = 44, 0.25
					result.Usage = &canonical
				}
				return result, nil
			}}
			applied, err := applyUsageBilling(context.Background(), usage.RequestID, usage, p,
				&billingDeps{deferredService: &DeferredService{}}, repo)
			sink := &atomicBillingLogSink{}
			writeUsageLogBestEffort(context.Background(), sink, usage, "atomic-fixture")
			require.Zero(t, sink.writes)
			if scenario == "error" || scenario == "missing_canonical" {
				require.Error(t, err)
				require.Zero(t, sink.timings)
				return
			}
			require.NoError(t, err)
			require.Equal(t, scenario == "new", applied)
			require.Equal(t, 0.25, usage.ActualCost)
			require.Equal(t, 1, sink.timings)
			require.Equal(t, 1, auth.invalidations, "first settlement and replay both invalidate without deltas")
		})
	}
}

func TestAtomicBillingServiceLegacyRepositoryKeepsExistingFallback(t *testing.T) {
	usage := &UsageLog{RequestID: "legacy-service", UserID: 1, APIKeyID: 2, AccountID: 3}
	p := &postUsageBillingParams{Cost: &CostBreakdown{ActualCost: 0.25}, User: &User{ID: 1},
		APIKey: &APIKey{ID: 2}, Account: &Account{ID: 3}, SimpleModeKeyRateLimitOnly: true}
	repo := &simpleModeUsageBillingRepoStub{}
	applied, err := applyUsageBilling(context.Background(), usage.RequestID, usage, p,
		&billingDeps{deferredService: &DeferredService{}}, repo)
	require.NoError(t, err)
	require.True(t, applied)
	require.Nil(t, repo.cmds[0].Usage)
	sink := &atomicBillingLogSink{}
	writeUsageLogBestEffort(context.Background(), sink, usage, "legacy-fixture")
	require.Equal(t, 1, sink.writes)
	require.Equal(t, 1, sink.timings)
}
