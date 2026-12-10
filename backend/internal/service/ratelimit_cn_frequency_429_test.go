//go:build unit

package service

import (
	"context"
	"math"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

// 智谱 GLM Coding Plan 实测 429 文案：额度充裕时的「限频」。
const zhipuFrequencyLimitedBody = `{"error":{"code":"1302","message":"您的账户已达到速率限制，请您控制请求频率"}}`

// 智谱错误码 1305 实测 429 文案：平台服务过载，与账号额度无关。
const zhipuOverloadLimitedBody = `{"error":{"code":"1305","message":"该模型当前访问量过大，请您稍后再试"}}`

// newZhipuCodingPlanAccount 构造一个智谱 Coding Plan 账号，Extra 带 5h/weekly
// 用量与重置快照（与 CNProviderQuotaService 写入的键一致）。
func newZhipuCodingPlanAccount(h5Used, weeklyUsed float64, resetIn time.Duration) *Account {
	extra := map[string]any{
		cnExtraKey(PlatformZhipu, cnExtraSuffix5hUsed):     h5Used,
		cnExtraKey(PlatformZhipu, cnExtraSuffixWeeklyUsed): weeklyUsed,
	}
	if resetIn > 0 {
		extra[cnExtraKey(PlatformZhipu, cnExtraSuffix5hReset)] = time.Now().Add(resetIn).UTC().Format(time.RFC3339)
		extra[cnExtraKey(PlatformZhipu, cnExtraSuffixWeeklyReset)] = time.Now().Add(4 * 24 * time.Hour).UTC().Format(time.RFC3339)
	}
	return &Account{
		ID:          701,
		Platform:    PlatformZhipu,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"account_mode": AccountModeCoding},
		Extra:       extra,
	}
}

func runZhipu429(service *RateLimitService, account *Account, body string) bool {
	return service.HandleUpstreamError(
		context.Background(),
		account,
		http.StatusTooManyRequests,
		http.Header{},
		[]byte(body),
	)
}

// API Key 的频率、额度和余额类 429 均不改变账号调度状态。
func TestHandleUpstreamError_ZhipuFrequency429SkipsCooldown(t *testing.T) {
	repo := &rateLimitAccountRepoStub{}
	service := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
	account := newZhipuCodingPlanAccount(12, 4, 4*time.Hour)

	runZhipu429(service, account, zhipuFrequencyLimitedBody)

	require.Equal(t, 0, repo.setErrorCalls, "a frequency 429 must never SetError")
	require.Zero(t, repo.rateLimitedCalls)
	require.Zero(t, repo.tempCalls)
}

func TestHandleUpstreamError_ZhipuOverload1305SkipsCooldown(t *testing.T) {
	repo := &rateLimitAccountRepoStub{}
	service := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
	account := newZhipuCodingPlanAccount(12, 4, 4*time.Hour)

	runZhipu429(service, account, zhipuOverloadLimitedBody)

	require.Equal(t, 0, repo.setErrorCalls, "a platform overload 429 must never SetError")
	require.Zero(t, repo.rateLimitedCalls)
	require.Zero(t, repo.tempCalls)
}

func TestHandleUpstreamError_ZhipuFrequency429WithExhaustedSnapshotSkipsCooldown(t *testing.T) {
	repo := &rateLimitAccountRepoStub{}
	service := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
	account := newZhipuCodingPlanAccount(100, 40, 2*time.Hour)

	runZhipu429(service, account, zhipuFrequencyLimitedBody)

	require.Equal(t, 0, repo.setErrorCalls)
	require.Zero(t, repo.rateLimitedCalls)
	require.Zero(t, repo.tempCalls)
}

func TestHandleUpstreamError_ZhipuQuotaWorded429SkipsCooldown(t *testing.T) {
	repo := &rateLimitAccountRepoStub{}
	service := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
	account := newZhipuCodingPlanAccount(12, 4, 2*time.Hour)
	body := `{"error":{"message":"已达速率限制：本月额度已用尽，请升级套餐"}}`

	runZhipu429(service, account, body)

	require.Zero(t, repo.rateLimitedCalls)
	require.Zero(t, repo.tempCalls)
}

func TestHandleUpstreamError_ZhipuInsufficientBalance429SkipsTempUnschedulable(t *testing.T) {
	repo := &rateLimitAccountRepoStub{}
	service := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
	account := newZhipuCodingPlanAccount(12, 4, 4*time.Hour)

	runZhipu429(service, account, `{"error":{"message":"余额不足，请充值"}}`)

	require.Equal(t, 0, repo.rateLimitedCalls)
	require.Zero(t, repo.tempCalls)
	require.Empty(t, repo.lastTempReason)
}

func TestCNProviderResponseIndicatesFrequencyLimit(t *testing.T) {
	cases := []struct {
		name string
		body string
		want bool
	}{
		{"zhipu frequency wording", zhipuFrequencyLimitedBody, true},
		{"generic too many requests", `{"error":{"message":"Too many requests, please slow down"}}`, true},
		{"openai style rate limit", `{"error":{"code":"rate_limit_exceeded","message":"Rate limit exceeded"}}`, true},
		{"quota wording wins", `{"error":{"message":"已达到速率限制，但本月额度已用尽"}}`, false},
		{"usage limit wording wins", `{"error":{"message":"You've reached your weekly usage limit"}}`, false},
		{"insufficient balance wins", `{"error":{"message":"insufficient balance"}}`, false},
		{"unrelated error", `{"error":{"message":"model not found"}}`, false},
		{"empty body", ``, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, cnProviderResponseIndicatesFrequencyLimit([]byte(tc.body)))
		})
	}
}

func TestCNProviderQuotaSnapshotNearExhausted(t *testing.T) {
	now := time.Now()
	require.False(t, cnProviderQuotaSnapshotNearExhausted(
		newZhipuCodingPlanAccount(12, 4, time.Hour), cnFrequencyLimitQuotaGuardPercent, now))
	require.True(t, cnProviderQuotaSnapshotNearExhausted(
		newZhipuCodingPlanAccount(90, 4, time.Hour), cnFrequencyLimitQuotaGuardPercent, now))
	require.True(t, cnProviderQuotaSnapshotNearExhausted(
		newZhipuCodingPlanAccount(12, 95, time.Hour), cnFrequencyLimitQuotaGuardPercent, now))

	// 快照缺失：无法证明与额度无关 → 保守视为接近耗尽（沿用窗口冷却）。
	require.True(t, cnProviderQuotaSnapshotNearExhausted(
		&Account{ID: 702, Platform: PlatformZhipu}, cnFrequencyLimitQuotaGuardPercent, now))
	require.True(t, cnProviderQuotaSnapshotNearExhausted(nil, cnFrequencyLimitQuotaGuardPercent, now))
}

func TestCNProviderQuotaGuardExpiredAndUnknownWindows(t *testing.T) {
	now := time.Now().UTC()
	for _, tc := range []struct {
		name        string
		used, reset any
		missing     bool
		want        bool
	}{
		{name: "expired_high", used: 100.0, reset: now.Add(-time.Second), want: false},
		{name: "exact_reset", used: 100.0, reset: now, want: false},
		{name: "future_high", used: 100.0, reset: now.Add(time.Hour), want: true},
		{name: "unknown_reset", used: 100.0, want: true},
		{name: "invalid_reset", used: 100.0, reset: "invalid", want: true},
		{name: "low_usage_unknown_reset", used: 12.0, want: true},
		{name: "low_usage_invalid_reset", used: 12.0, reset: "invalid", want: true},
		{name: "missing_used", missing: true, reset: now.Add(-time.Hour), want: true},
		{name: "nan", used: math.NaN(), reset: now.Add(-time.Hour), want: true},
		{name: "infinity", used: math.Inf(1), reset: now.Add(-time.Hour), want: true},
		{name: "negative", used: -1.0, reset: now.Add(-time.Hour), want: true},
		{name: "unknown_usage", used: "invalid", reset: now.Add(-time.Hour), want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newZhipuCodingPlanAccount(12, 4, time.Hour)
			key := cnExtraKey(a.Platform, cnExtraSuffix5hUsed)
			if tc.missing {
				delete(a.Extra, key)
			} else {
				a.Extra[key] = tc.used
			}
			a.Extra[cnExtraKey(a.Platform, cnExtraSuffix5hReset)] = tc.reset
			require.Equal(t, tc.want, cnProviderQuotaSnapshotNearExhausted(a, 90, now))
		})
	}
	for _, platform := range []string{PlatformOpenCodeGo, PlatformCommandCode} {
		a := newZhipuCodingPlanAccount(12, 4, time.Hour)
		a.Platform = platform
		a.Extra = map[string]any{}
		for _, suffix := range []string{cnExtraSuffix5hUsed, cnExtraSuffixWeeklyUsed, cnExtraSuffixMonthlyUsed} {
			a.Extra[cnExtraKey(platform, suffix)] = 12.0
		}
		for _, suffix := range []string{cnExtraSuffix5hReset, cnExtraSuffixWeeklyReset} {
			a.Extra[cnExtraKey(platform, suffix)] = now.Add(time.Hour)
		}
		a.Extra[cnExtraKey(platform, cnExtraSuffixMonthlyUsed)] = 100.0
		a.Extra[cnExtraKey(platform, cnExtraSuffixMonthlyReset)] = now
		require.False(t, cnProviderQuotaSnapshotNearExhausted(a, 90, now))
		a.Extra[cnExtraKey(platform, cnExtraSuffixMonthlyReset)] = now.Add(time.Hour)
		require.True(t, cnProviderQuotaSnapshotNearExhausted(a, 90, now))
	}
}

func TestHandleUpstreamErrorZhipuUnknownResetPreservesQuotaCooldown(t *testing.T) {
	for _, reset := range []any{nil, "invalid"} {
		repo := &rateLimitAccountRepoStub{}
		svc := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
		a := newZhipuCodingPlanAccount(12, 4, time.Hour)
		a.Extra[cnExtraKey(a.Platform, cnExtraSuffix5hReset)] = reset
		runZhipu429(svc, a, zhipuFrequencyLimitedBody)
		require.Zero(t, repo.rateLimitedCalls, "429 from one upstream must not cool down an aggregate API key")
		a.Type = AccountTypeOAuth
		runZhipu429(svc, a, zhipuFrequencyLimitedBody)
		require.Equal(t, 1, repo.rateLimitedCalls)
		require.True(t, repo.lastRateLimitedAt.After(time.Now().Add(3*24*time.Hour)), "未知窗口不能借另一窗口的未来reset被判为短时限频")
	}
}

func TestHandleUpstreamErrorZhipuExpiredHighQuotaUsesShortCooldown(t *testing.T) {
	repo := &rateLimitAccountRepoStub{}
	svc := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
	a := newZhipuCodingPlanAccount(100, 4, time.Hour)
	a.Extra[cnExtraKey(a.Platform, cnExtraSuffix5hReset)] = time.Now().Add(-time.Second)
	runZhipu429(svc, a, zhipuFrequencyLimitedBody)
	require.Zero(t, repo.rateLimitedCalls, "expired usage windows do not override the API key 429 exemption")
	a.Type = AccountTypeOAuth
	runZhipu429(svc, a, zhipuFrequencyLimitedBody)
	require.Equal(t, 1, repo.rateLimitedCalls)
	require.WithinDuration(t, time.Now().Add(defaultRateLimit429CooldownSeconds*time.Second), repo.lastRateLimitedAt, 30*time.Second)
}
