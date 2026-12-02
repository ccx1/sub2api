package service

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestCNBalanceObservationThresholdBoundaries(t *testing.T) {
	now := time.Now().UTC()
	for _, tc := range []struct {
		name, want string
		change     func(*Account, *cnBalanceObservation)
	}{
		{"zero", "ok", func(*Account, *cnBalanceObservation) {}},
		{"expired", "stale", func(_ *Account, o *cnBalanceObservation) { o.FreshUntil = now }},
		{"missing expiry", "stale", func(_ *Account, o *cnBalanceObservation) { o.FreshUntil = time.Time{} }},
		{"future", "unknown", func(_ *Account, o *cnBalanceObservation) { o.ObservedAt = now.Add(time.Minute) }},
		{"missing amount", "unknown", func(_ *Account, o *cnBalanceObservation) { o.Balance = nil }},
		{"missing currency", "unknown", func(_ *Account, o *cnBalanceObservation) { o.Currency = "" }},
		{"failed", "failed", func(_ *Account, o *cnBalanceObservation) { o.Status = "failed" }},
		{"unavailable", "failed", func(_ *Account, o *cnBalanceObservation) { o.Available = false }},
		{"rotated credential", "unknown", func(a *Account, _ *cnBalanceObservation) { a.Credentials["api_key"] = "replacement-fixture" }},
		{"custom endpoint", "unknown", func(a *Account, _ *cnBalanceObservation) { a.Credentials["base_url"] = "https://relay.invalid" }},
		{"coding", "unknown", func(a *Account, _ *cnBalanceObservation) { a.Credentials["account_mode"] = AccountModeCoding }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newDeepSeekBalanceProbeAccount()
			a.Credentials["base_url"] = DefaultDeepseekBaseURL
			zero := 0.0
			o := cnBalanceObservation{Identity: opsAccountIdentity(a), Status: "ok", Balance: &zero, Currency: "CNY", Available: true, ObservedAt: now.Add(-time.Minute), FreshUntil: now.Add(time.Minute)}
			tc.change(a, &o)
			a.Extra = map[string]any{"deepseek_balance_observation": o}
			item := opsBalanceAccount(a, now)
			require.Equal(t, tc.want, item.BalanceStatus)
			if tc.want == "ok" {
				require.NotNil(t, item.Balance)
				require.Zero(t, *item.Balance)
				require.Equal(t, "CNY", item.Unit)
			} else {
				require.Nil(t, item.Balance)
			}
		})
	}
}

func TestCNBalanceObservationBillingPrecedenceAndHorizon(t *testing.T) {
	now := time.Now().UTC()
	a := newDeepSeekBalanceProbeAccount()
	a.Credentials["base_url"] = DefaultDeepseekBaseURL
	cfg := &config.Config{}
	cfg.Gateway.CNProviders.BalanceCheckIntervalMinutes = 3
	s := &CNProviderBalanceService{cfg: cfg}
	o := s.balanceObservation(a, &CNProviderBalanceResult{Success: true, Available: true, Balance: 0, Currency: "CNY"}, now)
	a.Extra = map[string]any{"deepseek_balance_observation": o}
	cfg.Gateway.CNProviders.BalanceCheckIntervalMinutes = 60
	require.Equal(t, "ok", opsBalanceAccount(a, now.Add(5*time.Minute)).BalanceStatus)
	require.Equal(t, "stale", opsBalanceAccount(a, now.Add(6*time.Minute)).BalanceStatus)
	until := now.Add(time.Hour)
	b := &UpstreamBalanceSnapshot{Status: "ok", ReceivedAt: &now, FreshUntil: &until, Data: map[string]any{"remaining": 8.0, "unit": "USD"}}
	a.Extra[UpstreamBillingProbeExtraKey] = &UpstreamBillingProbeSnapshot{Status: "ok", Balance: b}
	require.Equal(t, 8.0, *opsBalanceAccount(a, now).Balance)
	b.Data["remaining"] = 0.0
	require.Zero(t, *opsBalanceAccount(a, now).Balance)
	b.Data["unlimited"] = true
	require.Nil(t, opsBalanceAccount(a, now).Balance)
	b.Status = "failed"
	require.Equal(t, "CNY", opsBalanceAccount(a, now).Unit)
	a.Platform, a.Credentials["base_url"] = PlatformKimi, "https://api.moonshot.ai/v1"
	require.False(t, cnBalanceObservationEligible(a))
}
