package service

import (
	"context"
	"strings"
	"time"
)

const monitorPrismRequestTimeout = 90 * time.Second
const monitorPrismHeaderTimeout = 75 * time.Second

var monitorPrismHTTPClient = newMonitorHTTPClient(monitorPrismRequestTimeout, monitorPrismHeaderTimeout)

// 复用关联账号的明确 Prism 配置；未关联或读取失败时不推测渠道能力。
func (s *ChannelMonitorService) prismQueueModels(ctx context.Context, m *ChannelMonitor) map[string]bool {
	if m.Provider != MonitorProviderOpenAI || defaultCheckMode(m.CheckMode) == MonitorCheckModeQuota ||
		m.AccountID == nil || s.quotaFetcher == nil || s.quotaFetcher.accounts == nil {
		return nil
	}
	account, err := s.quotaFetcher.accounts.GetByID(ctx, *m.AccountID)
	if err != nil || account == nil {
		return nil
	}
	models := make(map[string]bool)
	for _, model := range append([]string{m.PrimaryModel}, m.ExtraModels...) {
		effectiveModel := model
		if m.BodyOverrideMode == MonitorBodyOverrideModeReplace {
			effectiveModel = stringFromAny(m.BodyOverride["model"])
		}
		if strings.TrimSpace(effectiveModel) != "" && account.IsPrismBrowserEnabledForModel(effectiveModel) {
			models[model] = true
		}
	}
	return models
}

func monitorCheckBudget(prismModels map[string]bool) time.Duration {
	timeout := monitorRequestTimeout
	if len(prismModels) > 0 {
		timeout = monitorPrismRequestTimeout
	}
	return timeout + monitorPingTimeout + monitorRunOneBuffer
}
