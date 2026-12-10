package service

import (
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

func validateAccountAdoptedOptions(account *Account) error {
	if account == nil {
		return nil
	}
	if err := validateOpenAIVideoCreatePath(account, account.Credentials); err != nil {
		return err
	}
	if err := ValidateAccountProbePenaltyExtra(account.Extra); err != nil {
		return err
	}
	if raw, exists := account.Extra["claude_tool_text_recovery"]; exists {
		enabled, ok := raw.(bool)
		if !ok || enabled && (account.Platform != PlatformAnthropic || account.Type != AccountTypeAPIKey || account.IsVM2APIExecution() || account.IsShadow() || account.IsAnthropicPayloadPassthroughEnabled()) {
			return infraerrors.BadRequest("INVALID_CLAUDE_TOOL_RECOVERY", "tool text recovery requires a local Anthropic API key without original payload mode")
		}
	}
	if raw, exists := account.Extra["anthropic_payload_passthrough"]; exists {
		enabled, ok := raw.(bool)
		if !ok || enabled && !account.IsAnthropicPayloadPassthroughEnabled() {
			return infraerrors.BadRequest("INVALID_ANTHROPIC_PAYLOAD_MODE", "Original payload mode requires an Anthropic API key with compatibility passthrough enabled")
		}
	}
	if raw, exists := account.Extra[grokSkipServerErrorPauseExtraKey]; exists {
		enabled, ok := raw.(bool)
		if !ok || enabled && account.Platform != PlatformGrok {
			return infraerrors.BadRequest("INVALID_GROK_SERVER_PAUSE", "Grok server-error pause override requires a Grok account")
		}
	}
	if raw, exists := account.Extra["cache_ttl_billing_from_request"]; exists {
		enabled, ok := raw.(bool)
		if !ok || enabled && (account.Platform != PlatformAnthropic || account.Type != AccountTypeAPIKey) {
			return infraerrors.BadRequest("INVALID_CACHE_TTL_BILLING", "request TTL billing requires an Anthropic API key")
		}
	}
	if raw, exists := account.Extra["domestic_route_auto_schedule"]; exists {
		enabled, ok := raw.(bool)
		if !ok || enabled && (account.Type != AccountTypeAPIKey || account.IsShadow() || account.IsVM2APIExecution() || !strings.Contains("|deepseek|qwen|kimi|zhipu|minimax|", "|"+account.Platform+"|")) {
			return infraerrors.BadRequest("INVALID_DOMESTIC_ROUTE_PROBE", "domestic route probe requires a supported local API key account")
		}
	}
	if mode, exists := account.Credentials["qwen_video_protocol"]; exists && mode != "" && mode != "openai" && mode != "dashscope" && mode != "fixed_duration" {
		return infraerrors.BadRequest("INVALID_QWEN_VIDEO_PROTOCOL", "unsupported Qwen video protocol")
	}
	if raw, ok := account.Extra[AccountProbePenaltyExtraKey].(map[string]any); ok && raw["enabled"] == true && account.Platform != PlatformAnthropic {
		return infraerrors.BadRequest("INVALID_PROBE_PENALTY", "minimum request charge requires Anthropic")
	}
	return nil
}
