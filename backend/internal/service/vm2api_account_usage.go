package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"time"
)

type vm2apiUsageSnapshot struct {
	FiveHourUtilization *float64        `json:"utilization_5h"`
	SevenDayUtilization *float64        `json:"utilization_7d"`
	SonnetUtilization   *float64        `json:"utilization_7d_sonnet"`
	FableUtilization    *float64        `json:"utilization_7d_oi"`
	FiveHourReset       string          `json:"reset_5h"`
	SevenDayReset       string          `json:"reset_7d"`
	SonnetReset         string          `json:"reset_7d_sonnet"`
	FableReset          string          `json:"reset_7d_oi"`
	LastProbe           json.RawMessage `json:"last_probe"`
	CodexUsage          struct {
		Snapshot map[string]any `json:"snapshot"`
	} `json:"codex_usage"`
}

type vm2apiUsageWindow struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    string   `json:"resets_at"`
}

type vm2apiUsageProbe struct {
	OK       bool               `json:"ok"`
	VMID     string             `json:"vm_id"`
	ProbedAt string             `json:"probed_at"`
	FiveHour *vm2apiUsageWindow `json:"five_hour"`
	SevenDay *vm2apiUsageWindow `json:"seven_day"`
	Sonnet   *vm2apiUsageWindow `json:"seven_day_sonnet"`
	Fable    *vm2apiUsageWindow `json:"seven_day_oi"`
}

func (s *VM2APIService) accountUsage(ctx context.Context, account *Account, force bool) (*UsageInfo, error) {
	session, err := s.cpsQuotaSession(ctx, account)
	if err != nil {
		return nil, err
	}
	if session != nil {
		return s.cpsAccountUsage(ctx, account, force, session)
	}
	client, id, err := s.accountManagementClient(ctx, account, false)
	if err != nil {
		return nil, err
	}
	var detail struct {
		VM vm2apiUsageSnapshot `json:"vm"`
	}
	// 展示用量优先复用后台巡检刚读到的 VM 详情，账号列表不再为每个账号单独请求。
	raw, cached := client.recentDetail(id)
	if !cached {
		if err = client.call(ctx, http.MethodGet, "/vms/"+url.PathEscape(id), nil, &raw); err != nil {
			return nil, err
		}
		client.rememberDetail(id, raw)
	}
	if json.Unmarshal(raw, &detail) != nil {
		return nil, vm2apiFailure("inspect_vm", "invalid_response", "vm2api 返回不兼容响应", false)
	}
	info := detail.VM.usage()
	if !force {
		return info, nil
	}
	var probe vm2apiUsageProbe
	err = client.call(ctx, http.MethodPost, "/vms/"+url.PathEscape(id)+"/probe", map[string]any{}, &probe)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		info.Error = "VM 用量查询失败，请稍后重试"
		return info, nil
	}
	if probe.VMID != id {
		return nil, vm2apiQuotaResponseError()
	}
	updated := &UsageInfo{Source: "vm2api", UpdatedAt: vm2apiUsageTime(probe.ProbedAt),
		FiveHour: probe.FiveHour.progress(), SevenDay: probe.SevenDay.progress(),
		SevenDaySonnet: probe.Sonnet.progress(), SevenDayFable: probe.Fable.progress()}
	if !probe.OK {
		info.Error = "VM 用量查询未成功，请稍后重试"
		return info, nil
	}
	return updated, nil
}

func (snapshot *vm2apiUsageSnapshot) usage() *UsageInfo {
	info := &UsageInfo{Source: "vm2api", UpdatedAt: vm2apiSampleTime(snapshot.LastProbe),
		FiveHour:       vm2apiUsageProgress(snapshot.FiveHourUtilization, snapshot.FiveHourReset),
		SevenDay:       vm2apiUsageProgress(snapshot.SevenDayUtilization, snapshot.SevenDayReset),
		SevenDaySonnet: vm2apiUsageProgress(snapshot.SonnetUtilization, snapshot.SonnetReset),
		SevenDayFable:  vm2apiUsageProgress(snapshot.FableUtilization, snapshot.FableReset)}
	if info.UpdatedAt == nil {
		if value, ok := snapshot.CodexUsage.Snapshot["updated_at"].(string); ok {
			info.UpdatedAt = vm2apiUsageTime(value)
		}
	}
	return info
}

func (window *vm2apiUsageWindow) progress() *UsageProgress {
	if window == nil {
		return nil
	}
	return vm2apiUsageProgress(window.Utilization, window.ResetsAt)
}

func vm2apiUsageProgress(utilization *float64, reset string) *UsageProgress {
	if utilization == nil || math.IsNaN(*utilization) || math.IsInf(*utilization, 0) || *utilization < 0 {
		return nil
	}
	progress := &UsageProgress{Utilization: *utilization * 100, ResetsAt: vm2apiUsageTime(reset)}
	if progress.ResetsAt != nil {
		progress.RemainingSeconds = max(0, int(time.Until(*progress.ResetsAt).Seconds()))
	}
	return progress
}

func vm2apiUsageTime(value string) *time.Time {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return nil
	}
	return &parsed
}

func vm2apiSampleTime(raw json.RawMessage) *time.Time {
	var sample struct {
		At string `json:"at"`
	}
	if json.Unmarshal(raw, &sample) == nil {
		return vm2apiUsageTime(sample.At)
	}
	var legacy string
	if json.Unmarshal(raw, &legacy) == nil {
		return vm2apiUsageTime(legacy)
	}
	return nil
}

func (s *AccountUsageService) getVM2APIUsage(ctx context.Context, account *Account, force bool) (*UsageInfo, error) {
	info, err := s.vm2apiService.accountUsage(ctx, account, force)
	if err != nil {
		return info, err
	}
	needsProbe := info.FiveHour == nil || info.SevenDay == nil || info.UpdatedAt == nil || time.Since(*info.UpdatedAt) >= openAIProbeCacheTTL
	if !force && needsProbe && s.shouldProbeVM2APIUsage(account) {
		info, err = s.vm2apiService.accountUsage(ctx, account, true)
		if err != nil {
			return nil, err
		}
	}
	if account.Platform == PlatformOpenAI {
		for _, window := range []*UsageProgress{info.FiveHour, info.SevenDay} {
			if window != nil && window.ResetsAt != nil && !time.Now().Before(*window.ResetsAt) {
				window.Utilization = 0
			}
		}
	}
	if s.usageLogRepo == nil {
		return info, nil
	}
	if account.Platform != PlatformOpenAI {
		if s.cache != nil {
			s.addWindowStats(ctx, account, info)
		}
		return info, nil
	}
	for _, window := range []struct {
		progress *UsageProgress
		duration time.Duration
	}{
		{info.FiveHour, 5 * time.Hour}, {info.SevenDay, 7 * 24 * time.Hour},
	} {
		if window.progress == nil {
			continue
		}
		start := codexWindowStatsStart(window.progress, window.duration, time.Now())
		if stats, readErr := s.usageLogRepo.GetAccountWindowStats(ctx, account.ID, start); readErr == nil && stats != nil {
			window.progress.WindowStats = windowStatsFromAccountStats(stats)
		}
	}
	return info, nil
}

func (s *AccountUsageService) shouldProbeVM2APIUsage(account *Account) bool {
	if s.cache == nil {
		return true
	}
	// 切换到 VM 或切换连接时，不得命中原本地探测的限频状态。
	key := fmt.Sprintf("%d:%s", account.ID, account.GetExtraString(VM2APIConnectionIDExtraKey))
	now := time.Now()
	if cached, ok := s.cache.vm2apiProbeCache.Load(key); ok {
		if timestamp, valid := cached.(time.Time); valid && now.Sub(timestamp) < openAIProbeCacheTTL {
			return false
		}
	}
	s.cache.vm2apiProbeCache.Store(key, now)
	return true
}
