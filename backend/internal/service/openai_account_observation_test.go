package service

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOpenAIAccountObservationUnknownAndIndependentFreshness(t *testing.T) {
	stats := newOpenAIAccountRuntimeStats()
	unknown := stats.observation(7, time.Now())
	require.Equal(t, "unknown", unknown.Status)
	require.Nil(t, unknown.ErrorRateEWMA)
	require.Nil(t, unknown.FirstTokenMs)
	ttft := 120
	stats.report(7, true, &ttft)
	ready := stats.observation(7, time.Now())
	require.Equal(t, "ready", ready.Status)
	require.EqualValues(t, 1, ready.Samples)
	require.EqualValues(t, 1, ready.TTFTSamples)
	require.NotNil(t, ready.ErrorRateEWMA)
	require.Zero(t, *ready.ErrorRateEWMA)
	require.Equal(t, 120.0, *ready.FirstTokenMs)
	stat := stats.loadOrCreate(7)
	stat.lastTTFTObservedAt.Store(time.Now().Add(-6 * time.Minute).UnixNano())
	stats.report(7, false, nil)
	recentError := stats.observation(7, time.Now())
	require.Equal(t, "ready", recentError.Status)
	require.Nil(t, recentError.FirstTokenMs)
	require.NotNil(t, recentError.ErrorRateEWMA)
	stat.lastObservedAt.Store(time.Now().Add(-6 * time.Minute).UnixNano())
	stale := stats.observation(7, time.Now())
	require.Equal(t, "stale", stale.Status)
	require.Nil(t, stale.FirstTokenMs)
	require.Nil(t, stale.ErrorRateEWMA)
}

func TestOpenAIAccountObservationConcurrentCountsAndIsolation(t *testing.T) {
	stats := newOpenAIAccountRuntimeStats()
	var workers sync.WaitGroup
	for i := 0; i < 20; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for j := 0; j < 100; j++ {
				ttft := 100
				stats.report(7, true, &ttft)
				_ = stats.observation(7, time.Now())
			}
		}()
	}
	workers.Wait()
	view := stats.observation(7, time.Now())
	require.EqualValues(t, 2000, view.Samples)
	require.EqualValues(t, 2000, view.TTFTSamples)
	*view.FirstTokenMs = 0
	require.Equal(t, 100.0, *stats.observation(7, time.Now()).FirstTokenMs)
	require.Equal(t, "unknown", stats.observation(8, time.Now()).Status)
}

func TestOpenAIAccountScoreDiagnosticsUseLiveSchedulerObservations(t *testing.T) {
	stats := newOpenAIAccountRuntimeStats()
	fast, slow := 100, 500
	stats.report(7, true, &fast)
	stats.report(8, false, &slow)
	accounts := []*Account{{ID: 7}, {ID: 8}}
	weights := GatewayOpenAIWSSchedulerScoreWeightsView{ErrorRate: 1, TTFT: 1}
	legacy := buildOpenAIAccountSchedulerScoreSnapshot(accounts, nil, weights, false, nil)
	require.Equal(t, legacy[7].BaseScore, legacy[8].BaseScore)
	observed := buildOpenAIAccountSchedulerScoreSnapshot(accounts, nil, weights, false, nil, stats)
	require.InDelta(t, 2, observed[7].BaseScore, 0.0001)
	require.InDelta(t, 0.8, observed[8].BaseScore, 0.0001)
}
