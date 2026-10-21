package service

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func cpsQuotaSnapshotHeaders() http.Header {
	h := make(http.Header)
	h.Set("x-codex-primary-used-percent", "25")
	h.Set("x-codex-primary-window-minutes", "300")
	h.Set("x-codex-primary-reset-after-seconds", "3600")
	h.Set("x-codex-secondary-used-percent", "40")
	h.Set("x-codex-secondary-window-minutes", "10080")
	h.Set("x-codex-secondary-reset-after-seconds", "86400")
	return h
}

func TestOpenAICPSQuotaSnapshotPersistsHandshakeWithoutMetadataFrames(t *testing.T) {
	repo := &accountUsageCodexProbeRepo{updateExtraCh: make(chan map[string]any, 4)}
	s := &OpenAIGatewayService{accountRepo: repo, codexSnapshotThrottle: newAccountWriteThrottle(0)}
	a := cpsWSAccount()
	state := s.newOpenAICPSResponseState(t.Context(), a, cpsQuotaSnapshotHeaders(), "gpt-5.1")
	require.NotNil(t, state)
	select {
	case updates := <-repo.updateExtraCh:
		require.Equal(t, 25.0, updates["codex_5h_used_percent"])
		require.Equal(t, 40.0, updates["codex_7d_used_percent"])
		usageService := &AccountUsageService{}
		a.Extra = updates
		usage, err := usageService.getOpenAIUsage(t.Context(), a, false)
		require.NoError(t, err)
		require.NotNil(t, usage.FiveHour)
		require.NotNil(t, usage.SevenDay)
		require.Equal(t, 25.0, usage.FiveHour.Utilization)
		require.Equal(t, 40.0, usage.SevenDay.Utilization)
	case <-time.After(time.Second):
		t.Fatal("CPS handshake quota never reached the account usage snapshot")
	}
}

func TestOpenAICPSQuotaSnapshotKeepsWindowMappingOnPartialUpdates(t *testing.T) {
	for _, transportMerge := range []bool{false, true} {
		t.Run(map[bool]string{false: "metadata", true: "transport"}[transportMerge], func(t *testing.T) {
			var received []http.Header
			state := newOpenAICPSResponseState(cpsQuotaSnapshotHeaders(), func(h http.Header) {
				received = append(received, h)
			})
			received = nil
			if transportMerge {
				h := make(http.Header)
				h.Set("x-codex-primary-used-percent", "80")
				state.Merge(h)
			} else {
				require.True(t, state.Observe([]byte(`{"type":"response.metadata","headers":{"x-codex-primary-used-percent":"80"}}`)))
			}
			require.Len(t, received, 1)
			delta := buildCodexUsageExtraUpdates(ParseCodexRateLimitHeaders(received[0]), time.Now())
			require.NotContains(t, delta, "codex_7d_used_percent", "partial updates must not replay old utilization")
			require.NotContains(t, delta, "codex_5h_reset_at", "partial updates must not move the original reset deadline")
			updates := buildCodexUsageExtraUpdates(ParseCodexRateLimitHeaders(cpsQuotaSnapshotHeaders()), time.Now())
			for key, value := range delta {
				updates[key] = value
			}
			require.Equal(t, 80.0, updates["codex_5h_used_percent"])
			require.Equal(t, 40.0, updates["codex_7d_used_percent"])
			require.Equal(t, 300, updates["codex_5h_window_minutes"])
			require.Equal(t, 10080, updates["codex_7d_window_minutes"])
		})
	}
}

func TestOpenAICPSQuotaSnapshotIgnoresOtherQuotaDimensions(t *testing.T) {
	for _, dimension := range []string{"spark_model", "shadow", "active_limit"} {
		t.Run(dimension, func(t *testing.T) {
			repo := &accountUsageCodexProbeRepo{updateExtraCh: make(chan map[string]any, 4)}
			s := &OpenAIGatewayService{accountRepo: repo}
			a, model, h := cpsWSAccount(), "gpt-5.1", cpsQuotaSnapshotHeaders()
			switch dimension {
			case "spark_model":
				model = cpsSparkModel
			case "shadow":
				parentID := int64(100)
				a.ParentAccountID = &parentID
				a.QuotaDimension = QuotaDimensionSpark
			case "active_limit":
				h.Set("x-codex-active-limit", "codex_bengalfox")
			}
			state := s.newOpenAICPSResponseState(context.Background(), a, h, model)
			require.True(t, state.Observe([]byte(`{"type":"response.metadata","headers":{"x-codex-primary-used-percent":"100"}}`)))
			require.Empty(t, repo.updateExtraCh, "other quota dimensions must not overwrite the regular Codex snapshot")
		})
	}
}

func TestOpenAICPSQuotaSnapshotDoesNotResampleUnrelatedMetadata(t *testing.T) {
	calls := 0
	state := newOpenAICPSResponseState(cpsQuotaSnapshotHeaders(), func(http.Header) { calls++ })
	calls = 0
	state.Merge(http.Header{"X-Codex-Turn-State": {"next"}})
	require.True(t, state.Observe([]byte(`{"type":"response.metadata","headers":{"x-request-id":"request"}}`)))
	require.Zero(t, calls)
}

func TestShouldRefreshOpenAICodexSnapshot_CPSWithoutWSFlag(t *testing.T) {
	now := time.Now()
	usage := &UsageInfo{FiveHour: &UsageProgress{}, SevenDay: &UsageProgress{}}
	for _, test := range []struct {
		name string
		age  time.Duration
		want bool
	}{
		{"fresh", time.Minute, false},
		{"stale", openAIProbeCacheTTL + time.Minute, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := cpsWSAccount()
			a.Extra["codex_usage_updated_at"] = now.Add(-test.age).Format(time.RFC3339)
			require.False(t, a.IsOpenAIResponsesWebSocketV2Enabled())
			require.Equal(t, test.want, shouldRefreshOpenAICodexSnapshot(a, usage, now))
		})
	}
}
