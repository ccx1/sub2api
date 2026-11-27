package service

import (
	"context"
	"math"
	"time"
)

const openAIAccountObservationMaxAge = 5 * time.Minute

// 观测来自本进程的实际请求结果，EWMA是调度信号，不是持久化故障比例。
type OpenAIAccountRuntimeObservation struct {
	AccountID      int64      `json:"account_id"`
	Status         string     `json:"status"`
	Source         string     `json:"source"`
	Samples        int64      `json:"samples"`
	TTFTSamples    int64      `json:"ttft_samples"`
	ObservedAt     *time.Time `json:"observed_at"`
	TTFTObservedAt *time.Time `json:"ttft_observed_at"`
	ErrorRateEWMA  *float64   `json:"error_rate_ewma"`
	FirstTokenMs   *float64   `json:"first_token_ms"`
}

func (s *openAIAccountRuntimeStats) observation(accountID int64, now time.Time) OpenAIAccountRuntimeObservation {
	out := OpenAIAccountRuntimeObservation{AccountID: accountID, Status: "unknown", Source: "process_local_scheduler_ewma"}
	if s == nil || accountID <= 0 {
		return out
	}
	value, ok := s.accounts.Load(accountID)
	if !ok {
		return out
	}
	stat, ok := value.(*openAIAccountRuntimeStat)
	if !ok || stat == nil {
		return out
	}
	out.Samples, out.TTFTSamples = stat.sampleCount.Load(), stat.ttftSamples.Load()
	observedAt := time.Unix(0, stat.lastObservedAt.Load())
	if out.Samples <= 0 || stat.lastObservedAt.Load() <= 0 {
		return out
	}
	out.ObservedAt = &observedAt
	if observedAt.After(now) || now.Sub(observedAt) > openAIAccountObservationMaxAge {
		out.Status = "stale"
		return out
	}
	out.Status = "ready"
	errorRate, ttft, hasTTFT := s.snapshot(accountID)
	if !math.IsNaN(errorRate) && !math.IsInf(errorRate, 0) {
		out.ErrorRateEWMA = &errorRate
	}
	ttftAt := time.Unix(0, stat.lastTTFTObservedAt.Load())
	if stat.lastTTFTObservedAt.Load() > 0 {
		out.TTFTObservedAt = &ttftAt
	}
	if hasTTFT && out.TTFTSamples > 0 && !ttftAt.After(now) && now.Sub(ttftAt) <= openAIAccountObservationMaxAge && !math.IsNaN(ttft) && !math.IsInf(ttft, 0) {
		out.FirstTokenMs = &ttft
	}
	return out
}

func (s *OpenAIGatewayService) SnapshotOpenAIAccountRuntimeObservations(ctx context.Context, accountIDs []int64) map[int64]OpenAIAccountRuntimeObservation {
	var stats *openAIAccountRuntimeStats
	if scheduler, ok := s.getOpenAIAccountScheduler(ctx).(*defaultOpenAIAccountScheduler); ok {
		stats = scheduler.stats
	}
	result := make(map[int64]OpenAIAccountRuntimeObservation, len(accountIDs))
	now := time.Now()
	for _, id := range accountIDs {
		if id > 0 {
			result[id] = stats.observation(id, now)
		}
	}
	return result
}

func (s *OpenAIGatewayService) BuildOpenAIAccountSchedulerScoreSnapshot(ctx context.Context, accounts []*Account, loadMap map[int64]*AccountLoadInfo) map[int64]OpenAIAccountSchedulerScoreSnapshot {
	if s == nil {
		return BuildOpenAIAccountSchedulerScoreSnapshot(accounts, loadMap)
	}
	var stats *openAIAccountRuntimeStats
	if scheduler, ok := s.getOpenAIAccountScheduler(ctx).(*defaultOpenAIAccountScheduler); ok {
		stats = scheduler.stats
	}
	return buildOpenAIAccountSchedulerScoreSnapshot(accounts, loadMap, s.openAIWSSchedulerWeightsForRequest(ctx), s.isOpenAIAdvancedSchedulerStickyWeightedEnabled(ctx), s.openAIOAuthSchedulingRateMultiplier(ctx), stats)
}
