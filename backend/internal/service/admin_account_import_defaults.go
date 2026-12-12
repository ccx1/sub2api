package service

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
)

// 创建专用入口；显式字段按配置族优先，避免默认值把请求的代理改为另一种模式。
func (s *adminServiceImpl) applyAccountImportDefaults(ctx context.Context, input *CreateAccountInput) (*CreateAccountInput, error) {
	prepared := *input
	prepared.Extra = cloneAccountImportMap(input.Extra)
	DropRetiredAccountExtra(prepared.Extra)
	prepared.Credentials = cloneAccountImportMap(input.Credentials)
	prepared.GroupIDs = slices.Clone(input.GroupIDs)
	prepared.ProxyID = cloneAccountValuePointer(input.ProxyID)
	defer func() {
		// 请求中的 0 表示显式直连；只在默认值决策后转换为数据库空关联。
		if prepared.ProxyID != nil && *prepared.ProxyID == 0 {
			prepared.ProxyID = nil
		}
	}()
	if input.SkipImportDefaults || s.settingService == nil {
		return &prepared, applyAccountImportExecutionDefaults(&prepared, &AccountImportSettings{})
	}
	settings, err := s.settingService.GetAccountImportSettings(ctx)
	if err != nil {
		return nil, err
	}
	if !settings.Enabled {
		return &prepared, applyAccountImportExecutionDefaults(&prepared, &AccountImportSettings{})
	}
	applyAccountImportSchedulingThreshold(&prepared, settings)
	if prepared.Extra == nil {
		prepared.Extra = make(map[string]any)
	}
	if err := s.applyExternalHostingImportDefaults(ctx, &prepared, settings); err != nil {
		return nil, err
	}
	if (&Account{Extra: prepared.Extra}).IsVM2APIExecution() {
		applyAccountImportModelCapabilities(&prepared, settings)
		return &prepared, nil
	}
	if isUpstreamBillingProbeAccount(&Account{Platform: prepared.Platform, Type: prepared.Type, Extra: prepared.Extra}) {
		if prepared.GroupSyncEnabled == nil {
			groupSync := settings.GroupSyncEnabled && (prepared.ProbeEnabled == nil || *prepared.ProbeEnabled)
			prepared.GroupSyncEnabled = &groupSync
		}
		if prepared.ProbeEnabled == nil && (prepared.GroupSyncEnabled == nil || !*prepared.GroupSyncEnabled) {
			prepared.ProbeEnabled = cloneAccountValuePointer(&settings.ProbeEnabled)
		}
	}
	applyAccountImportGatewayDefaults(&prepared, settings)
	if prepared.Type == AccountTypeAPIKey && (&Account{Platform: prepared.Platform, Type: prepared.Type}).IsHeaderOverrideEligible() {
		_, explicitEnabled := prepared.Credentials[credKeyHeaderOverrideEnabled]
		_, explicitHeaders := prepared.Credentials[credKeyHeaderOverrides]
		if !explicitEnabled && !explicitHeaders {
			if prepared.Credentials == nil {
				prepared.Credentials = make(map[string]any)
			}
			for _, key := range []string{credKeyHeaderOverrideEnabled, credKeyHeaderOverrides} {
				if value, exists := settings.Credentials[key]; exists {
					prepared.Credentials[key] = cloneAccountImportValue(value)
				}
			}
		}
	}
	if settings.ErrorRules != nil && prepared.Credentials["temp_unschedulable_enabled"] == nil && prepared.Credentials["temp_unschedulable_rules"] == nil {
		if prepared.Credentials == nil {
			prepared.Credentials = make(map[string]any)
		}
		prepared.Credentials["temp_unschedulable_enabled"] = settings.ErrorRules.Enabled
		raw, _ := json.Marshal(settings.ErrorRules.Rules)
		var rules []any
		if err := json.Unmarshal(raw, &rules); err != nil {
			return nil, err
		}
		prepared.Credentials["temp_unschedulable_rules"] = rules
	}
	if prepared.ProtectionEnabled == nil && !hasAccountImportExtra(prepared.Extra, []string{AntiDegradationExtraKey, AntiDegradeMarkerExtraKey, ProtectionScopeExtraKey}) {
		prepared.ProtectionEnabled = cloneAccountValuePointer(&settings.ProtectionEnabled)
	}
	if err := s.applyAccountImportProxyDefaults(ctx, &prepared, settings); err != nil {
		return nil, err
	}
	copyAccountImportExtraFamily(prepared.Extra, settings.Extra, accountImportRegionKeys)
	copyAccountImportExtraFamily(prepared.Extra, settings.Extra, []string{UpstreamCostGuardExtraKey})
	if prepared.Platform == PlatformOpenAI && (prepared.Type == AccountTypeOAuth || prepared.Type == AccountTypeSetupToken) {
		copyAccountImportExtraFamily(prepared.Extra, settings.Extra, []string{"codex_request_compression"})
	}
	if prepared.Platform == PlatformGrok {
		copyAccountImportExtraFamily(prepared.Extra, settings.Extra, []string{grokSkipServerErrorPauseExtraKey})
	}
	if prepared.Type == AccountTypeServiceAccount {
		// 逐字段继承；文件中显式 0/null 优先，配额用量不属于可导入默认值。
		for _, key := range accountQuotaConfigKeys {
			copyAccountImportExtraFamily(prepared.Extra, settings.Extra, []string{key})
		}
	}
	if prepared.Platform == PlatformAnthropic && prepared.Type == AccountTypeAPIKey {
		copyAccountImportExtraFamily(prepared.Extra, settings.Extra, []string{"anthropic_passthrough", "anthropic_payload_passthrough"})
		copyAccountImportExtraFamily(prepared.Extra, settings.Extra, []string{anthropicStripClaudeCodeIdentityExtraKey})
		copyAccountImportExtraFamily(prepared.Extra, settings.Extra, []string{"cache_ttl_billing_from_request"})
	}
	if prepared.Platform == PlatformAnthropic {
		copyAccountImportExtraFamily(prepared.Extra, settings.Extra, []string{AccountProbePenaltyExtraKey})
	}
	if prepared.Type == AccountTypeAPIKey && domesticRouteModel(&Account{Platform: prepared.Platform, Type: prepared.Type, Credentials: prepared.Credentials}) != "" {
		copyAccountImportExtraFamily(prepared.Extra, settings.Extra, []string{"domestic_route_auto_schedule"})
	}
	if prepared.Type == AccountTypeAPIKey && (prepared.Platform == PlatformOpenAI || prepared.Platform == PlatformQwen) {
		if _, exists := prepared.Credentials["openai_capabilities"]; !exists {
			if value, ok := settings.Credentials["openai_capabilities"]; ok {
				prepared.Credentials["openai_capabilities"] = cloneAccountImportValue(value)
			}
		}
		if prepared.Platform == PlatformQwen {
			if _, exists := prepared.Credentials["qwen_video_protocol"]; !exists {
				if value, ok := settings.Credentials["qwen_video_protocol"]; ok {
					prepared.Credentials["qwen_video_protocol"] = value
				}
			}
		}
	}
	if prepared.Platform == PlatformOpenAI {
		if prepared.Type == AccountTypeAPIKey && isCustomOpenAITierEndpoint((&Account{Credentials: prepared.Credentials}).GetCredential("base_url")) {
			copyAccountImportExtraFamily(prepared.Extra, settings.Extra, []string{OpenAIIgnoreDefaultServiceTierDowngradeExtraKey})
		}
		copyAccountImportExtraFamily(prepared.Extra, settings.Extra, []string{AccountExtraOpenAIImageSizeTiers})
		copyAccountImportExtraFamily(prepared.Extra, settings.Extra, []string{openAIRequestTimezoneExtraKey})
		copyAccountImportExtraFamily(prepared.Extra, settings.Extra, []string{OpenAIUploadTimeoutExtraKey})
	}
	applyAccountImportExcelBPSDefault(&prepared, settings)
	if prepared.Platform == PlatformOpenAI && prepared.Type == AccountTypeOAuth {
		copyAccountImportExtraFamily(prepared.Extra, settings.Extra, PrismBrowserExtraKeys())
	}
	// BPS 账号不走打票链路，打票默认值不适用。
	if isOpenAICodexTicketAccount(&Account{Platform: prepared.Platform, Type: prepared.Type, Credentials: prepared.Credentials, Extra: prepared.Extra}) {
		if prepared.CodexTicketEnabled == nil && !hasAccountImportExtra(prepared.Extra, []string{OpenAICodexTicketEnabledExtraKey}) {
			prepared.CodexTicketEnabled = cloneAccountValuePointer(&settings.CodexTicketEnabled)
		}
		copyAccountImportExtraFamily(prepared.Extra, settings.Extra, accountImportTicketProxyKeys)
		copyAccountImportExtraFamily(prepared.Extra, settings.Extra, accountImportTicketCredentialKeys)
	}
	if settings.OpenAIRPMLimit != nil && (&Account{Platform: prepared.Platform, Type: prepared.Type, Credentials: prepared.Credentials, Extra: prepared.Extra}).SupportsOpenAIRPMLimit() {
		if _, configured := prepared.Extra["base_rpm"]; !configured {
			prepared.Extra["base_rpm"] = *settings.OpenAIRPMLimit
		}
	}
	return &prepared, nil
}

// 只给满足 BPS 条件的 ChatGPT OAuth 账号补齐整族 BPS 配置；导入数据显式填写任一 BPS 字段（含 false）时保留原值。
func applyAccountImportExcelBPSDefault(input *CreateAccountInput, settings *AccountImportSettings) {
	if !settings.ExcelBPSEnabled || hasAccountImportExtra(input.Extra, excelBPSExtraKeys) {
		return
	}
	if excelBPSEligible(input.Platform, input.Type, input.Credentials) {
		replaceExcelBPSExtra(input.Extra, excelBPSExtra(settings.ExcelBPSOptions))
	}
}

func (s *adminServiceImpl) applyAccountImportProxyDefaults(ctx context.Context, input *CreateAccountInput, settings *AccountImportSettings) error {
	if input.ProxyID != nil || hasAccountImportExtra(input.Extra, accountImportRoutingKeys) {
		return nil
	}
	switch settings.ProxyMode {
	case "fixed":
		if err := validateAccountImportFixedProxy(ctx, s.proxyRepo, *settings.ProxyID); err != nil {
			return err
		}
		input.ProxyID = cloneAccountValuePointer(settings.ProxyID)
	case "random":
		copyAccountImportExtraFamily(input.Extra, settings.Extra, accountImportRoutingKeys[1:])
		input.Extra[ProxyModeExtraKey] = ProxyModeRandom
	case "direct":
		input.ProxyID = nil
	}
	return nil
}

func hasAccountImportExtra(extra map[string]any, keys []string) bool {
	for _, key := range keys {
		if _, exists := extra[key]; exists {
			return true
		}
	}
	return false
}

func copyAccountImportExtraFamily(target, defaults map[string]any, keys []string) {
	if hasAccountImportExtra(target, keys) {
		return
	}
	for _, key := range keys {
		if value, exists := defaults[key]; exists {
			target[key] = cloneAccountImportValue(value)
		}
	}
}

func cloneAccountImportMap(source map[string]any) map[string]any {
	if source == nil {
		return nil
	}
	cloned := make(map[string]any, len(source))
	for key, value := range source {
		cloned[key] = cloneAccountImportValue(value)
	}
	return cloned
}

func cloneAccountImportValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneAccountImportMap(typed)
	case map[string]string:
		return maps.Clone(typed)
	case []any:
		cloned := make([]any, len(typed))
		for i, item := range typed {
			cloned[i] = cloneAccountImportValue(item)
		}
		return cloned
	case []int64:
		return slices.Clone(typed)
	case []string:
		return slices.Clone(typed)
	default:
		return value
	}
}
