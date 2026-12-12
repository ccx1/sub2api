package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const SettingKeyAccountImportSettings = "account_import_settings"

type AccountImportSettings struct {
	JSONImportAutoSchedule map[string]bool          `json:"json_import_auto_schedule,omitempty"`
	TwoFALoginAutoSchedule map[string]bool          `json:"two_fa_login_auto_schedule,omitempty"`
	ProbeEnabled           bool                     `json:"upstream_billing_probe_enabled"`
	GroupSyncEnabled       bool                     `json:"upstream_billing_group_sync_enabled"`
	Credentials            map[string]any           `json:"credentials,omitempty"`
	OpenAIRPMLimit         *int                     `json:"openai_rpm_limit,omitempty"`
	ErrorRules             *AccountImportErrorRules `json:"error_rules,omitempty"`
	Enabled                bool                     `json:"enabled"`
	ProtectionEnabled      bool                     `json:"protection_enabled"`
	CodexTicketEnabled     bool                     `json:"codex_ticket_enabled"`
	ExcelBPSEnabled        bool                     `json:"excel_bps_enabled"`
	ExecutionMode          string                   `json:"execution_mode"`
	VM2APIConnectionID     string                   `json:"vm2api_connection_id"`
	// 旧配置缺少该字段时按“对所有模型启用、子选项关闭”读取，与原导入行为一致。
	ExcelBPSOptions ExcelBPSOptions `json:"excel_bps_options"`
	ProxyMode       string          `json:"proxy_mode"`
	ProxyID         *int64          `json:"proxy_id"`
	Extra           map[string]any  `json:"extra"`
}

func DefaultAccountImportSettings() AccountImportSettings {
	return AccountImportSettings{
		ProtectionEnabled: true, CodexTicketEnabled: true,
		ExecutionMode: AccountExecutionModeLocal,
		ProxyMode:     "preserve", Extra: map[string]any{},
	}
}

func (s *SettingService) GetAccountImportSettings(ctx context.Context) (*AccountImportSettings, error) {
	if s == nil || s.settingRepo == nil {
		return nil, infraerrors.ServiceUnavailable("ACCOUNT_IMPORT_SETTINGS_UNAVAILABLE", "账号导入默认设置服务不可用")
	}
	settings := DefaultAccountImportSettings()
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyAccountImportSettings)
	if errors.Is(err, ErrSettingNotFound) {
		return &settings, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read account import settings: %w", err)
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if strings.TrimSpace(raw) == "null" || decoder.Decode(&settings) != nil {
		return nil, invalidStoredAccountImportSettings()
	}
	if decoder.Decode(new(any)) != io.EOF {
		return nil, invalidStoredAccountImportSettings()
	}
	if err := normalizeAccountImportSettings(&settings); err != nil {
		return nil, invalidStoredAccountImportSettings()
	}
	return &settings, nil
}

func invalidStoredAccountImportSettings() error {
	return infraerrors.InternalServer("ACCOUNT_IMPORT_SETTINGS_INVALID", "已保存的账号导入默认设置无效，请重新配置")
}

func (s *SettingService) UpdateAccountImportSettings(ctx context.Context, input AccountImportSettings) (*AccountImportSettings, error) {
	if s == nil || s.settingRepo == nil {
		return nil, infraerrors.ServiceUnavailable("ACCOUNT_IMPORT_SETTINGS_UNAVAILABLE", "账号导入默认设置服务不可用")
	}
	input.Extra = cloneAccountImportMap(input.Extra)
	input.Credentials = cloneAccountImportMap(input.Credentials)
	input.ProxyID = cloneAccountValuePointer(input.ProxyID)
	if err := normalizeAccountImportSettings(&input); err != nil {
		return nil, err
	}
	if input.Enabled {
		if err := validateAccountImportProxyReferences(ctx, s.proxyRepo, &input); err != nil {
			return nil, err
		}
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	if err := s.settingRepo.Set(ctx, SettingKeyAccountImportSettings, string(raw)); err != nil {
		return nil, fmt.Errorf("save account import settings: %w", err)
	}
	return &input, nil
}

var accountImportRoutingKeys = []string{
	ProxyModeExtraKey, RandomProxyPoolScopeExtraKey, RandomProxyPoolIDsExtraKey,
	RandomProxyGroupIDExtraKey, RandomProxyEmptyPoolPolicyExtraKey, RandomProxyMaxReuseMinutesExtraKey,
	RandomProxyRegionFallbackExtraKey,
}

var accountImportRegionKeys = []string{
	ProxyRegionModeExtraKey, ProxyRegionCountryExtraKey, ProxyRegionFallbackCountryExtraKey,
}

var accountImportTicketProxyKeys = []string{
	CodexTicketProxyModeExtraKey, CodexTicketProxyIDExtraKey,
	CodexTicketProxyStrategyExtraKey,
}

var accountImportTicketCredentialKeys = []string{CodexTicketCredentialPolicyExtraKey}

func normalizeAccountImportSettings(settings *AccountImportSettings) error {
	DropRetiredAccountExtra(settings.Extra)
	for _, choices := range []map[string]bool{settings.JSONImportAutoSchedule, settings.TwoFALoginAutoSchedule} {
		for platform := range choices {
			if !isKnownAccountImportPlatform(platform) {
				return infraerrors.BadRequest("INVALID_IMPORT_SCHEDULING", "unknown platform in import scheduling")
			}
		}
	}
	if settings.GroupSyncEnabled && !settings.ProbeEnabled {
		return ErrUpstreamBillingGroupSyncRequiresProbe
	}
	if settings.OpenAIRPMLimit != nil {
		if err := ValidateOpenAIRPMLimit(*settings.OpenAIRPMLimit); err != nil {
			return err
		}
	}
	for key := range settings.Credentials {
		if key == "pool_mode" || key == "pool_error_guard" || key == openAIVideoCreatePathCredential {
			continue
		}
		if key == accountSchedulingThresholdCredentialKey {
			continue
		}
		if key != "openai_capabilities" && key != "qwen_video_protocol" && key != GeminiExplicitCacheUpstreamCredentialKey && key != GeminiExplicitCacheUpstreamMaxTTLCredentialKey && key != qwenSessionCacheCredential && key != qwenStrictSessionCredential && key != credKeyHeaderOverrideEnabled && key != credKeyHeaderOverrides {
			return invalidGatewayOptions()
		}
	}
	if err := NormalizeHeaderOverrideCredentials(settings.Credentials); err != nil {
		return err
	}
	if err := ValidatePoolErrorGuard(settings.Credentials); err != nil {
		return err
	}
	if err := ValidateHeaderOverrideVariableUsage(AccountTypeAPIKey, settings.Credentials); err != nil {
		return err
	}
	if err := validateAccountGatewayValues(settings.Extra, settings.Credentials); err != nil {
		return err
	}
	if err := validateAccountImportErrorRules(settings.ErrorRules); err != nil {
		return err
	}
	mode, err := normalizeAccountExecutionMode(settings.ExecutionMode)
	if err != nil {
		return err
	}
	settings.ExecutionMode = mode
	settings.VM2APIConnectionID = strings.TrimSpace(settings.VM2APIConnectionID)
	if mode == AccountExecutionModeVM2API {
		if settings.ProbeEnabled || settings.GroupSyncEnabled {
			return infraerrors.BadRequest("VM2API_EXECUTION_CONFLICT", "VM 导入默认不能开启本地上游账单探测或分组同步")
		}
		if settings.VM2APIConnectionID == "" {
			return infraerrors.BadRequest("INVALID_VM2API_CONNECTION", "VM 导入默认必须选择有效连接")
		}
		if settings.CodexTicketEnabled || settings.ExcelBPSEnabled || hasLocalExecutionStrategy(settings.Extra) {
			return infraerrors.BadRequest("VM2API_EXECUTION_CONFLICT", "VM 导入默认不能同时开启打票、借票、Excel / BPS 或 Prism")
		}
	}
	settings.ProxyMode = strings.TrimSpace(settings.ProxyMode)
	switch settings.ProxyMode {
	case "preserve", "direct", "random":
		if settings.ProxyID != nil && *settings.ProxyID != 0 {
			return infraerrors.BadRequest("INVALID_ACCOUNT_IMPORT_PROXY", "只有固定代理模式可以设置代理 ID")
		}
		settings.ProxyID = nil
	case "fixed":
		if settings.ProxyID == nil || *settings.ProxyID <= 0 || *settings.ProxyID > 1<<53-1 {
			return infraerrors.BadRequest("INVALID_ACCOUNT_IMPORT_PROXY", "固定代理模式必须选择有效代理")
		}
	default:
		return infraerrors.BadRequest("INVALID_ACCOUNT_IMPORT_PROXY_MODE", "导入默认代理模式必须是保留、直连、固定或随机")
	}
	options, err := normalizeExcelBPSOptions(settings.ExcelBPSOptions)
	if err != nil {
		return err
	}
	settings.ExcelBPSOptions = options
	if settings.Extra == nil {
		settings.Extra = map[string]any{}
	}
	if err := validateAccountImportExtra(settings.Extra); err != nil {
		return err
	}
	normalizeRandomProxyPoolExtra(settings.Extra)
	normalizeProxyRegionExtra(settings.Extra)
	return nil
}

func validateAccountImportExtra(extra map[string]any) error {
	if err := NormalizeUpstreamCostGuardExtra(extra); err != nil {
		return err
	}
	allowed := make(map[string]bool)
	allowed[UpstreamCostGuardExtraKey] = true
	for _, key := range []string{"anthropic_passthrough", "anthropic_payload_passthrough"} {
		allowed[key] = true
		if value, exists := extra[key]; exists {
			if _, ok := value.(bool); !ok {
				return invalidGatewayOptions()
			}
		}
	}
	for _, key := range openAIPassthroughImportKeys {
		allowed[key] = true
		if value, exists := extra[key]; exists {
			if _, valid := value.(bool); !valid {
				return invalidGatewayOptions()
			}
		}
	}
	clearDisabledOpenAIPassthroughFilter(extra)
	allowed[featureKeyWebSearchEmulation] = true
	allowed[OpenAIChatSessionIDExtraKey] = true
	allowed["codex_request_compression"] = true
	allowed[imageInputModelsExtraKey] = true
	allowed[chatReasoningContentExtraKey] = true
	allowed[AccountExtraOpenAIImageSizeTiers] = true
	if err := ValidateOpenAIImageSizeTiersExtra(extra); err != nil {
		return err
	}
	for _, key := range accountQuotaConfigKeys {
		allowed[key] = true
	}
	if err := validateAccountQuotaConfig(extra); err != nil {
		return err
	}
	allowed[anthropicStripClaudeCodeIdentityExtraKey] = true
	for _, key := range []string{"cache_ttl_billing_from_request", "domestic_route_auto_schedule", grokSkipServerErrorPauseExtraKey, OpenAIIgnoreDefaultServiceTierDowngradeExtraKey} {
		allowed[key] = true
		if value, exists := extra[key]; exists {
			if _, ok := value.(bool); !ok {
				return infraerrors.BadRequest("INVALID_ACCOUNT_IMPORT_EXTRA", key+" must be boolean")
			}
		}
	}
	allowed[AccountProbePenaltyExtraKey] = true
	if err := ValidateAccountProbePenaltyExtra(extra); err != nil {
		return err
	}
	if err := validateAnthropicStripIdentityExtra(PlatformAnthropic, AccountTypeAPIKey, extra); err != nil {
		return err
	}
	allowed[openAIRequestTimezoneExtraKey] = true
	allowed[OpenAIUploadTimeoutExtraKey] = true
	if err := ValidateOpenAIUploadTimeoutExtra(PlatformOpenAI, extra); err != nil {
		return err
	}
	if err := ValidateOpenAIRequestTimezoneExtra(PlatformOpenAI, extra); err != nil {
		return err
	}
	for _, keys := range [][]string{accountImportRoutingKeys[1:], accountImportRegionKeys, accountImportTicketProxyKeys, accountImportTicketCredentialKeys, PrismBrowserExtraKeys()} {
		for _, key := range keys {
			allowed[key] = true
		}
	}
	for key := range extra {
		if !allowed[key] {
			return infraerrors.BadRequest("INVALID_ACCOUNT_IMPORT_EXTRA", "导入默认设置包含不支持的字段: "+key)
		}
	}
	if raw, exists := extra[RandomProxyEmptyPoolPolicyExtraKey]; exists {
		policy, ok := raw.(string)
		if !ok || (policy != RandomProxyEmptyPoolPolicyReject && policy != RandomProxyEmptyPoolPolicyDisable && policy != RandomProxyEmptyPoolPolicyDirect) {
			return infraerrors.BadRequest("INVALID_ACCOUNT_IMPORT_EMPTY_POOL_POLICY", "随机代理空池策略无效")
		}
	}
	for _, validate := range []func(map[string]any) error{
		ValidateRandomProxyPoolExtra, ValidateRandomProxyReuseExtra, ValidateProxyRegionExtra, ValidateCodexTicketProxyExtra, NormalizePrismBrowserExtra,
	} {
		if err := validate(extra); err != nil {
			return err
		}
	}
	return nil
}

func validateAccountImportProxyReferences(ctx context.Context, repo ProxyRepository, settings *AccountImportSettings) error {
	if settings.ProxyMode == "fixed" {
		if err := validateAccountImportFixedProxy(ctx, repo, *settings.ProxyID); err != nil {
			return err
		}
	}
	admin := &adminServiceImpl{proxyRepo: repo}
	if settings.ProxyMode == "random" {
		extra := maps.Clone(settings.Extra)
		extra[ProxyModeExtraKey] = ProxyModeRandom
		if err := admin.validateAccountRandomProxyGroup(ctx, &Account{Extra: extra}); err != nil {
			return err
		}
	}
	return admin.validateCodexTicketProxyAvailable(ctx, settings.Extra)
}

func validateAccountImportFixedProxy(ctx context.Context, repo ProxyRepository, id int64) error {
	if repo == nil {
		return infraerrors.BadRequest("ACCOUNT_IMPORT_PROXY_UNAVAILABLE", "默认固定代理不可用")
	}
	proxy, err := repo.GetByID(ctx, id)
	if err != nil || proxy == nil || proxy.ID != id || !proxy.IsActive() || proxy.IsExpired(time.Now()) {
		return infraerrors.BadRequest("ACCOUNT_IMPORT_PROXY_UNAVAILABLE", "默认固定代理不存在、已停用或已过期")
	}
	return nil
}
