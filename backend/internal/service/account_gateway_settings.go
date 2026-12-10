package service

import (
	"context"
	"encoding/json"
	"maps"
	"math"
	"strconv"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var explicitCacheCredentialKeys = []string{GeminiExplicitCacheUpstreamCredentialKey, GeminiExplicitCacheUpstreamMaxTTLCredentialKey}
var qwenCacheCredentialKeys = []string{qwenSessionCacheCredential, qwenStrictSessionCredential}
var openAIPassthroughImportKeys = []string{"openai_passthrough", "openai_passthrough_model_filter"}

func clearDisabledOpenAIPassthroughFilter(extra map[string]any) {
	if enabled, configured := extra["openai_passthrough"].(bool); configured && !enabled {
		extra["openai_passthrough_model_filter"] = false
	}
}

func invalidGatewayOptions() error {
	return infraerrors.BadRequest("INVALID_ACCOUNT_GATEWAY_OPTIONS", "搜索仿真或显式缓存配置无效，或账号类型不适用")
}

func validateAccountGatewayValues(extra, credentials map[string]any) error {
	if err := ValidatePoolErrorGuard(credentials); err != nil {
		return err
	}
	if raw, configured := credentials[openAIVideoCreatePathCredential]; configured {
		if _, err := normalizeOpenAIVideoCreatePath(raw); err != nil {
			return err
		}
	}
	if value, exists := extra["codex_request_compression"]; exists {
		if _, valid := value.(bool); !valid {
			return invalidGatewayOptions()
		}
	}
	if err := validateAccountSchedulingThresholdCredentials(nil, credentials); err != nil {
		return err
	}
	if value, configured := extra[OpenAIChatSessionIDExtraKey]; configured {
		if _, valid := value.(bool); !valid {
			return invalidGatewayOptions()
		}
	}
	if err := normalizeAccountModelCapabilities(extra); err != nil {
		return err
	}
	if value, exists := extra["openai_passthrough_model_filter"]; exists {
		if _, valid := value.(bool); !valid {
			return invalidGatewayOptions()
		}
	}
	if err := validateQwenCacheCredentials(credentials); err != nil {
		return invalidGatewayOptions()
	}
	if mode, ok := extra[featureKeyWebSearchEmulation]; ok && mode != nil {
		switch mode {
		case WebSearchModeDefault, WebSearchModeEnabled, WebSearchModeDisabled, true, false:
		default:
			return invalidGatewayOptions()
		}
	}
	if enabled, ok := credentials[GeminiExplicitCacheUpstreamCredentialKey]; ok && enabled != nil {
		if _, valid := enabled.(bool); !valid {
			return invalidGatewayOptions()
		}
	}
	if value, ok := credentials[GeminiExplicitCacheUpstreamMaxTTLCredentialKey]; ok && value != nil {
		if _, valid := accountGatewayTTLSeconds(value); !valid {
			return invalidGatewayOptions()
		}
	}
	return nil
}

func accountGatewayTTLSeconds(value any) (float64, bool) {
	var seconds float64
	switch v := value.(type) {
	case int:
		seconds = float64(v)
	case int64:
		seconds = float64(v)
	case float64:
		seconds = v
	case json.Number:
		parsed, err := v.Float64()
		if err != nil {
			return 0, false
		}
		seconds = parsed
	case string:
		parsed, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return 0, false
		}
		seconds = parsed
	default:
		return 0, false
	}
	return seconds, !math.IsNaN(seconds) && !math.IsInf(seconds, 0) && seconds >= 0 && seconds <= float64(math.MaxInt64/int64(time.Second)) && math.Trunc(seconds) == seconds
}

func validateAccountGatewayPatch(account *Account, extra, credentials map[string]any) error {
	if err := validateOpenAIVideoCreatePath(account, credentials); err != nil {
		return err
	}
	if _, exists := extra["codex_request_compression"]; exists {
		if account == nil || account.Platform != PlatformOpenAI || (account.Type != AccountTypeOAuth && account.Type != AccountTypeSetupToken) {
			return invalidGatewayOptions()
		}
	}
	if err := validateAccountSchedulingThresholdCredentials(account, credentials); err != nil {
		return err
	}
	if _, configured := extra[OpenAIChatSessionIDExtraKey]; configured {
		if account == nil || !account.IsOpenAIApiKey() {
			return invalidGatewayOptions()
		}
	}
	if err := validateAccountModelCapabilities(account, extra); err != nil {
		return err
	}
	if err := validateOpenAIRPMExtra(account, extra); err != nil {
		return err
	}
	if err := validateAccountGatewayValues(extra, credentials); err != nil {
		return err
	}
	if _, configured := extra["openai_passthrough_model_filter"]; configured {
		if account == nil || account.Platform != PlatformOpenAI || (account.Type != AccountTypeAPIKey && account.Type != AccountTypeOAuth && account.Type != AccountTypeSetupToken) {
			return invalidGatewayOptions()
		}
	}
	if hasAccountImportExtra(credentials, qwenCacheCredentialKeys) &&
		(account == nil || account.Platform != PlatformQwen || account.Type != AccountTypeAPIKey || account.IsVM2APIExecution()) {
		return invalidGatewayOptions()
	}
	if _, ok := extra[featureKeyWebSearchEmulation]; ok {
		if account == nil || account.Type != AccountTypeAPIKey || (account.Platform != PlatformAnthropic && account.Platform != PlatformOpenAI) {
			return invalidGatewayOptions()
		}
	}
	if hasAccountImportExtra(credentials, explicitCacheCredentialKeys) {
		if account == nil || account.Platform != PlatformGemini || account.Type != AccountTypeAPIKey || account.IsVM2APIExecution() {
			return invalidGatewayOptions()
		}
		merged := *account
		merged.Credentials = maps.Clone(account.Credentials)
		if merged.Credentials == nil {
			merged.Credentials = map[string]any{}
		}
		maps.Copy(merged.Credentials, credentials)
		if merged.GeminiExplicitCacheUpstreamEnabled() && isOfficialGeminiAPIBaseURL(merged.GetCredential("base_url")) {
			return invalidGatewayOptions()
		}
	}
	return nil
}

func (s *adminServiceImpl) validateBulkAccountGatewayOptions(ctx context.Context, input *BulkUpdateAccountsInput) error {
	if _, configured := input.Extra["codex_request_compression"]; configured {
		for _, id := range input.AccountIDs {
			account, err := s.accountRepo.GetByID(ctx, id)
			if err != nil {
				return err
			}
			if err := validateAccountGatewayPatch(account, input.Extra, input.Credentials); err != nil {
				return err
			}
		}
		return nil
	}
	if !hasAccountImportExtra(input.Credentials, []string{accountSchedulingThresholdCredentialKey, openAIVideoCreatePathCredential}) && !hasAccountImportExtra(input.Credentials, explicitCacheCredentialKeys) && !hasAccountImportExtra(input.Credentials, qwenCacheCredentialKeys) && !hasAccountImportExtra(input.Extra, []string{OpenAIChatSessionIDExtraKey, imageInputModelsExtraKey, chatReasoningContentExtraKey, featureKeyWebSearchEmulation, "openai_passthrough_model_filter", "base_rpm", AccountExecutionModeExtraKey, "openai_siwc", excelBPSExtraKey, "openai_prism_browser", "openai_copilot_sdk"}) {
		return nil
	}
	for _, id := range input.AccountIDs {
		account, err := s.accountRepo.GetByID(ctx, id)
		if err != nil {
			return err
		}
		if err := validateAccountGatewayPatch(account, input.Extra, input.Credentials); err != nil {
			return err
		}
	}
	return nil
}

func applyAccountImportGatewayDefaults(input *CreateAccountInput, settings *AccountImportSettings) {
	applyAccountImportModelCapabilities(input, settings)
	applyOpenAIVideoImportDefault(input, settings)
	applyAccountImportPoolGuardDefaults(input, settings)
	if input.Platform == PlatformOpenAI && (input.Type == AccountTypeAPIKey || input.Type == AccountTypeOAuth || input.Type == AccountTypeSetupToken) {
		if input.Extra == nil {
			input.Extra = map[string]any{}
		}
		copyAccountImportExtraFamily(input.Extra, settings.Extra, []string{"openai_passthrough", "openai_oauth_passthrough"})
		if !(&Account{Platform: input.Platform, Type: input.Type, Extra: input.Extra}).IsCopilotSDKEnabled() {
			copyAccountImportExtraFamily(input.Extra, settings.Extra, []string{"openai_passthrough_model_filter"})
		}
		clearDisabledOpenAIPassthroughFilter(input.Extra)
	}
	if input.Type != AccountTypeAPIKey {
		return
	}
	if input.Platform == PlatformOpenAI {
		copyAccountImportExtraFamily(input.Extra, settings.Extra, []string{OpenAIChatSessionIDExtraKey})
	}
	if input.Platform == PlatformAnthropic || input.Platform == PlatformOpenAI {
		copyAccountImportExtraFamily(input.Extra, settings.Extra, []string{featureKeyWebSearchEmulation})
	}
	if input.Platform == PlatformQwen {
		if input.Credentials == nil {
			input.Credentials = map[string]any{}
		}
		for _, key := range qwenCacheCredentialKeys {
			if _, exists := input.Credentials[key]; !exists {
				if value, configured := settings.Credentials[key]; configured {
					input.Credentials[key] = value
				}
			}
		}
	}
	if input.Platform != PlatformGemini || isOfficialGeminiAPIBaseURL((&Account{Credentials: input.Credentials}).GetCredential("base_url")) {
		return
	}
	if input.Credentials == nil {
		input.Credentials = map[string]any{}
	}
	for _, key := range explicitCacheCredentialKeys {
		if _, exists := input.Credentials[key]; !exists {
			if value, configured := settings.Credentials[key]; configured {
				input.Credentials[key] = value
			}
		}
	}
	if !(&Account{Credentials: input.Credentials, Type: AccountTypeAPIKey}).GeminiExplicitCacheUpstreamEnabled() {
		delete(input.Credentials, GeminiExplicitCacheUpstreamMaxTTLCredentialKey)
	}
}
