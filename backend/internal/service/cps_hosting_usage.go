package service

import "context"

func (s *VM2APIService) cpsAccountUsage(ctx context.Context, account *Account, force bool, session *cpsHostingQuotaSession) (*UsageInfo, error) {
	usage, err := session.readQuota(ctx, force)
	if err != nil {
		return nil, err
	}
	if err = s.cpsQuotaSessionCurrent(ctx, account, session); err != nil {
		return nil, err
	}
	info := &UsageInfo{Source: ExternalHostingProviderCPS}
	if usage.RateLimit != nil {
		info.FiveHour = cpsHostingUsageProgress(usage.RateLimit.PrimaryWindow)
		info.SevenDay = cpsHostingUsageProgress(usage.RateLimit.SecondaryWindow)
	}
	return info, nil
}

func cpsHostingUsageProgress(window *OpenAIRateLimitWindow) *UsageProgress {
	if window == nil {
		return nil
	}
	return &UsageProgress{Utilization: window.UsedPercent}
}
