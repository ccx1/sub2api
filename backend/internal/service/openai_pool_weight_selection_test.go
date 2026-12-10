//go:build unit

package service

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

type poolWeightSelectionCache struct {
	schedulerTestGatewayCache
	boundIDs []int64
}

func (c *poolWeightSelectionCache) SetSessionAccountID(ctx context.Context, groupID int64, session string, id int64, ttl time.Duration) error {
	c.boundIDs = append(c.boundIDs, id)
	return c.schedulerTestGatewayCache.SetSessionAccountID(ctx, groupID, session, id, ttl)
}

func newPoolWeightSelectionService(t *testing.T, concurrency schedulerTestConcurrencyCache) (*OpenAIGatewayService, []Account, *poolWeightSelectionCache) {
	t.Helper()
	previous, _ := openAIAdvancedSchedulerSettingCache.Load().(*cachedOpenAIAdvancedSchedulerSetting)
	t.Cleanup(func() { openAIAdvancedSchedulerSettingCache.Store(previous) })
	openAIAdvancedSchedulerSettingCache.Store(&cachedOpenAIAdvancedSchedulerSetting{expiresAt: math.MaxInt64})
	accounts := []Account{
		{ID: 125501, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			Concurrency: 10, GroupIDs: []int64{1255}, Extra: map[string]any{OpenAIPoolWeightExtraKey: 1}},
		{ID: 125502, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			Concurrency: 10, GroupIDs: []int64{1255}, Extra: map[string]any{OpenAIPoolWeightExtraKey: 3}},
	}
	if concurrency.loadMap == nil {
		concurrency.loadMap = map[int64]*AccountLoadInfo{125501: {AccountID: 125501}, 125502: {AccountID: 125502, LoadRate: 20}}
	}
	cfg := newSchedulerTestOpenAIWSV2Config()
	cfg.Gateway.Scheduling.LoadBatchEnabled = true
	cache := &poolWeightSelectionCache{}
	svc := &OpenAIGatewayService{accountRepo: stubOpenAIAccountRepo{accounts: accounts}, cache: cache,
		cfg: cfg, concurrencyService: NewConcurrencyService(concurrency)}
	return svc, accounts, cache
}

func requirePoolWeightSelection(t *testing.T, selection *AccountSelectionResult, err error, want int64) {
	t.Helper()
	require.NoError(t, err)
	require.NotNil(t, selection)
	if selection.ReleaseFunc != nil {
		t.Cleanup(selection.ReleaseFunc)
	}
	require.NotNil(t, selection.Account)
	require.True(t, selection.Acquired)
	require.Nil(t, selection.WaitPlan)
	require.Equal(t, want, selection.Account.ID)
}

func TestOpenAIPoolWeightSelectionProductionEntryUsesEveryShare(t *testing.T) {
	for slot, want := range []int64{125501, 125502, 125502, 125502} {
		t.Run(strconv.Itoa(slot), func(t *testing.T) {
			attempted := []int64{}
			svc, _, _ := newPoolWeightSelectionService(t, schedulerTestConcurrencyCache{acquiredIDs: &attempted})
			draws := 0
			ctx := context.WithValue(context.Background(), openAIPoolWeightDrawKey{}, func(total int) int {
				draws++
				require.Equal(t, 4, total)
				return slot
			})
			groupID := int64(1255)
			selection, decision, err := svc.SelectAccountWithScheduler(ctx, &groupID, "", "", "gpt-5.1", nil, OpenAIUpstreamTransportAny, false)
			requirePoolWeightSelection(t, selection, err, want)
			require.Equal(t, 1, draws)
			require.Equal(t, []int64{want}, attempted)
			require.Equal(t, openAIAccountScheduleLayerLoadBalance, decision.Layer)
		})
	}
}

func TestOpenAIPoolWeightSelectionSlotRaceRetainsFallbackAndOwnership(t *testing.T) {
	attempted, released := []int64{}, []int64{}
	svc, accounts, cache := newPoolWeightSelectionService(t, schedulerTestConcurrencyCache{
		acquiredIDs: &attempted, releasedIDs: &released,
		acquireResults: map[int64]bool{125503: false, 125501: false, 125502: true},
		loadMap:        map[int64]*AccountLoadInfo{125501: {AccountID: 125501}, 125502: {AccountID: 125502, LoadRate: 20}, 125503: {AccountID: 125503, LoadRate: 40}},
	})
	accounts[1].Extra[OpenAIPoolWeightExtraKey] = 1
	third := accounts[1]
	third.ID, third.Extra = 125503, map[string]any{OpenAIPoolWeightExtraKey: 3}
	svc.accountRepo = stubOpenAIAccountRepo{accounts: append(accounts, third)}
	ctx := context.WithValue(context.Background(), openAIPoolWeightDrawKey{}, func(total int) int { require.Equal(t, 5, total); return 4 })
	groupID := int64(1255)
	selection, err := svc.SelectAccountWithLoadAwareness(ctx, &groupID, "slot-race", "gpt-5.1", nil)
	require.NoError(t, err)
	require.NotNil(t, selection)
	t.Cleanup(func() {
		if selection.ReleaseFunc != nil {
			selection.ReleaseFunc()
		}
		require.Equal(t, []int64{125502}, released)
	})
	require.Equal(t, int64(125502), selection.Account.ID)
	require.Equal(t, []int64{125503, 125501, 125502}, attempted)
	require.Equal(t, []int64{125502}, cache.boundIDs)
	require.Empty(t, released, "only the caller releases the acquired slot")
}

func TestOpenAIPoolWeightSelectionPreservesEligibilityAndHealth(t *testing.T) {
	for _, branch := range []string{"excluded", "disabled", "priority", "load80", "health"} {
		t.Run(branch, func(t *testing.T) {
			attempted := []int64{}
			loads := map[int64]*AccountLoadInfo{125501: {AccountID: 125501}, 125502: {AccountID: 125502, LoadRate: 20}}
			svc, accounts, _ := newPoolWeightSelectionService(t, schedulerTestConcurrencyCache{acquiredIDs: &attempted, loadMap: loads})
			var excluded map[int64]struct{}
			switch branch {
			case "excluded":
				excluded = map[int64]struct{}{125502: {}}
			case "disabled":
				accounts[1].Schedulable = false
			case "priority":
				accounts[1].Priority = 1
			case "load80":
				loads[125502].LoadRate = 80
			case "health":
				for range 5 {
					svc.ReportOpenAIAccountScheduleResult(&accounts[1], "gpt-5.1", false, nil)
				}
			}
			ctx := context.WithValue(context.Background(), openAIPoolWeightDrawKey{}, func(int) int { t.Fatal("ineligible weighted peer must not draw"); return 0 })
			groupID := int64(1255)
			selection, err := svc.SelectAccountWithLoadAwareness(ctx, &groupID, "", "gpt-5.1", excluded)
			requirePoolWeightSelection(t, selection, err, 125501)
			require.Equal(t, []int64{125501}, attempted)
		})
	}
}

func TestOpenAIPoolWeightSelectionPreservesExistingPolicies(t *testing.T) {
	for _, branch := range []string{"sticky", "compact", "low_rate", "composite", "non_token", "advanced"} {
		t.Run(branch, func(t *testing.T) {
			attempted := []int64{}
			svc, accounts, cache := newPoolWeightSelectionService(t, schedulerTestConcurrencyCache{acquiredIDs: &attempted})
			ctx := context.WithValue(context.Background(), openAIPoolWeightDrawKey{}, func(int) int { t.Fatal("pool shares must not replace this policy"); return 0 })
			session, compact, tokenCost, want := "", false, true, int64(125501)
			switch branch {
			case "sticky":
				accounts[1].Priority = -1
				session = "owner"
				cache.sessionBindings = map[string]int64{svc.openAISessionCacheKey(session): 125501}
			case "compact":
				accounts[1].Extra["openai_compact_supported"] = true
				compact, want = true, 125502
			case "low_rate":
				accounts[0].RateMultiplier, accounts[1].RateMultiplier = floatPtr(0.1), floatPtr(1)
				openAIAdvancedSchedulerSettingCache.Store(&cachedOpenAIAdvancedSchedulerSetting{lowUpstreamRatePriorityEnabled: true, expiresAt: math.MaxInt64})
			case "composite":
				ctx = context.WithValue(ctx, ctxkey.Group, &Group{ID: 1255, Platform: PlatformComposite})
			case "non_token":
				tokenCost = false
			case "advanced":
				openAIAdvancedSchedulerSettingCache.Store(&cachedOpenAIAdvancedSchedulerSetting{enabled: true, expiresAt: math.MaxInt64})
				svc.cfg.Gateway.OpenAIWS.LBTopK = 1
				svc.cfg.Gateway.OpenAIWS.SchedulerScoreWeights.Priority = 1
				accounts[1].Priority = 10
			}
			groupID := int64(1255)
			selection, decision, err := svc.SelectAccountWithSchedulerForCapability(ctx, &groupID, "", session, "gpt-5.1", nil, OpenAIUpstreamTransportAny, "", compact, false, tokenCost)
			requirePoolWeightSelection(t, selection, err, want)
			require.Equal(t, []int64{want}, attempted)
			require.Equal(t, branch == "sticky", decision.StickySessionHit)
		})
	}
}

func TestOpenAIPoolWeightSelectionPreservesPreviousResponseOwner(t *testing.T) {
	attempted := []int64{}
	svc, accounts, _ := newPoolWeightSelectionService(t, schedulerTestConcurrencyCache{acquiredIDs: &attempted})
	accounts[0].Extra[OpenAIPoolWeightExtraKey] = 10
	for i := range accounts {
		accounts[i].Extra["openai_apikey_responses_websockets_v2_enabled"] = true
	}
	accounts[1].Priority = 10
	ctx := context.WithValue(context.Background(), openAIPoolWeightDrawKey{}, func(int) int {
		t.Fatal("a previous-response owner must be resolved before pool shares")
		return 0
	})
	groupID := int64(1255)
	require.NoError(t, svc.getOpenAIWSStateStore().BindResponseAccount(ctx, groupID, "resp_pool_weight_owner", 125502, time.Hour))
	selection, decision, err := svc.SelectAccountWithSchedulerForCapability(ctx, &groupID, "resp_pool_weight_owner", "", "gpt-5.1", nil,
		OpenAIUpstreamTransportResponsesWebsocketV2Ingress, OpenAIEndpointCapabilityChatCompletions, false, true, true)
	requirePoolWeightSelection(t, selection, err, 125502)
	require.Equal(t, []int64{125502}, attempted)
	require.Equal(t, openAIAccountScheduleLayerPreviousResponse, decision.Layer)
	require.True(t, decision.StickyPreviousHit)
	require.False(t, decision.StickySessionHit)
}

func TestOpenAIPoolWeightNormalizesAdministratorValues(t *testing.T) {
	for _, tc := range []struct {
		value any
		want  int
	}{{nil, 1}, {0, 1}, {-3, 1}, {2.5, 1}, {"NaN", 1}, {"Inf", 1}, {3.0, 3}, {"4", 4}, {1e30, 10}} {
		account := Account{Extra: map[string]any{OpenAIPoolWeightExtraKey: tc.value}}
		require.Equal(t, tc.want, account.OpenAIPoolWeight())
	}
}

func TestOpenAIPoolWeightRealReportsPenalizeAndRecover(t *testing.T) {
	svc, accounts, _ := newPoolWeightSelectionService(t, schedulerTestConcurrencyCache{})
	for range 5 {
		svc.ReportOpenAIAccountScheduleResult(&accounts[1], "gpt-5.1", false, nil)
	}
	require.Nil(t, svc.getOpenAIAccountScheduler(t.Context()))
	stats := svc.getOpenAIAccountRuntimeStats()
	for _, recovered := range []bool{false, true} {
		if recovered {
			for range 5 {
				svc.ReportOpenAIAccountScheduleResult(&accounts[1], "gpt-5.1", true, nil)
			}
		}
		draws := 0
		ctx := context.WithValue(t.Context(), openAIPoolWeightDrawKey{}, func(total int) int {
			draws++
			require.Equal(t, 4, total)
			return 3
		})
		groupID, want, expectedDraws := int64(1255), int64(125501), 0
		if recovered {
			want, expectedDraws = 125502, 1
		}
		selection, _, err := svc.SelectAccountWithScheduler(ctx, &groupID, "", "", "gpt-5.1", nil, OpenAIUpstreamTransportAny, false)
		requirePoolWeightSelection(t, selection, err, want)
		require.Equal(t, expectedDraws, draws)
		require.Same(t, stats, svc.getOpenAIAccountRuntimeStats())
	}
}

func TestOpenAIPoolWeightSharedReportsSurviveSchedulerToggleOnce(t *testing.T) {
	svc, accounts, _ := newPoolWeightSelectionService(t, schedulerTestConcurrencyCache{})
	stats := svc.getOpenAIAccountRuntimeStats()
	for i, advanced := range []bool{false, true, false, true} {
		openAIAdvancedSchedulerSettingCache.Store(&cachedOpenAIAdvancedSchedulerSetting{enabled: advanced, expiresAt: math.MaxInt64})
		svc.ReportOpenAIAccountScheduleResult(&accounts[1], "gpt-5.1", false, nil)
		stat := stats.loadOrCreate(accounts[1].ID)
		require.Equal(t, int64(i+1), stat.sampleCount.Load())
		rate, _, _ := stats.snapshot(accounts[1].ID)
		require.InDelta(t, 1-math.Pow(0.8, float64(i+1)), rate, 1e-12)
		if advanced {
			scheduler, ok := svc.getOpenAIAccountScheduler(t.Context()).(*defaultOpenAIAccountScheduler)
			require.True(t, ok)
			require.Same(t, stats, scheduler.stats)
		}
	}
}

func TestOpenAIPoolWeightReportsKeepRequestScopedAttribution(t *testing.T) {
	svc, accounts, _ := newPoolWeightSelectionService(t, schedulerTestConcurrencyCache{})
	stats := svc.getOpenAIAccountRuntimeStats()
	for _, failure := range []error{context.Canceled, ErrOpenAIWSModelUnavailable, errGatewayContextRejection, ErrRandomProxyChanged} {
		for _, success := range []bool{false, true} {
			if success && failure == errGatewayContextRejection {
				continue // 成功上游遇到上下文拒绝时保留原有恢复语义。
			}
			require.False(t, svc.ReportOpenAIAccountScheduleResult(&accounts[1], "gpt-5.1", success, nil, fmt.Errorf("forward: %w", failure)))
		}
	}
	require.Zero(t, stats.size())
	svc.ReportOpenAIAccountScheduleResult(&accounts[1], "gpt-5.1", false, nil, context.DeadlineExceeded)
	require.Equal(t, int64(1), stats.loadOrCreate(accounts[1].ID).sampleCount.Load())
	rate, _, _ := stats.snapshot(accounts[1].ID)
	require.InDelta(t, 0.2, rate, 1e-12)
}
