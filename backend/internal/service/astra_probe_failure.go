package service

import (
	"net/http"
	"strings"

	"github.com/tidwall/gjson"
)

// 认证、配额和模型能力问题不会因换出口消失，不能消耗整个轮换预算。
func AstraProbeFailureReason(result *OpenAICodexStateProbeResult) string {
	if result == nil {
		return "target_probe_failed"
	}
	switch result.Failure {
	case OpenAICodexStateFailureNetworkError, OpenAICodexStateFailureCancelled:
		return "target_probe_failed"
	case OpenAICodexStateFailureAccountError:
		return "target_probe_auth_failed"
	case OpenAICodexStateFailureQuotaExhausted:
		return "target_probe_quota_exhausted"
	case OpenAICodexStateFailureModelUnsupported, OpenAICodexStateFailureUnsupported:
		return "target_probe_unsupported"
	case OpenAICodexStateFailureRateLimited:
		if astraProbeQuotaExhausted(result.Detail) {
			return "target_probe_quota_exhausted"
		}
		return "target_probe_rate_limited"
	case OpenAICodexStateFailureStreamError, OpenAICodexStateFailureUpstreamError:
		if astraProbeQuotaExhausted(result.Detail) {
			return "target_probe_quota_exhausted"
		}
	case "route_changed":
		return "target_route_changed"
	}
	if result.Verdict == OpenAICodexStateDegraded {
		return "target_probe_degraded"
	}
	if result.Verdict == OpenAICodexStateHealthy {
		return ""
	}
	return "target_probe_failed"
}

// 在脱敏为展示文案之前保留失败事件的结构化类别，避免错误码随 message 提取丢失。
func openAICodexStateStructuredFailure(payload []byte) string {
	switch AstraSourceHTTPFailureReason(http.StatusBadRequest, payload) {
	case "source_probe_auth_failed":
		return OpenAICodexStateFailureAccountError
	case "source_probe_rate_limited":
		return OpenAICodexStateFailureRateLimited
	case "source_probe_quota_exhausted":
		return OpenAICodexStateFailureQuotaExhausted
	case "source_probe_unsupported":
		return OpenAICodexStateFailureModelUnsupported
	}
	return ""
}

func AstraProbeFailureNonRetryable(reason string) bool {
	switch reason {
	case "source_probe_auth_failed", "source_probe_rate_limited", "source_probe_quota_exhausted", "source_probe_unsupported",
		"target_probe_auth_failed", "target_probe_rate_limited", "target_probe_quota_exhausted", "target_probe_unsupported":
		return true
	}
	return false
}

func AstraSourceHTTPFailureReason(status int, body []byte) string {
	codes, detail := astraSourceErrorFields(body)
	if status >= 400 && astraProbeQuotaExhausted(detail) {
		return "source_probe_quota_exhausted"
	}
	for _, code := range codes {
		switch strings.ToLower(code) {
		case "authentication_error", "invalid_api_key", "token_expired", "invalid_token", "token_revoked", "account_deactivated":
			return "source_probe_auth_failed"
		case "rate_limit_exceeded", "rate_limit_error", "rate_limited":
			return "source_probe_rate_limited"
		case "model_not_found", "model_not_supported", "unsupported_model":
			return "source_probe_unsupported"
		}
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return "source_probe_auth_failed"
	case http.StatusTooManyRequests:
		return "source_probe_rate_limited"
	case http.StatusBadRequest, http.StatusNotFound:
		detail = strings.ToLower(detail)
		if strings.Contains(detail, "model_not_found") || strings.Contains(detail, "model_not_supported") || strings.Contains(detail, "unsupported_model") || (strings.Contains(detail, "model") && strings.Contains(detail, "not supported")) {
			return "source_probe_unsupported"
		}
	}
	return ""
}

func astraSourceErrorFields(body []byte) ([]string, string) {
	if !gjson.ValidBytes(body) {
		return nil, ""
	}
	var codes, details []string
	for _, prefix := range []string{"error.", "response.error.", ""} {
		for _, field := range []string{"code", "type", "message"} {
			value := gjson.GetBytes(body, prefix+field).String()
			details = append(details, value)
			if field != "message" {
				codes = append(codes, value)
			}
		}
	}
	return codes, strings.Join(details, " ")
}

func astraProbeQuotaExhausted(detail string) bool {
	detail = strings.ToLower(detail)
	for _, marker := range []string{"insufficient_quota", "usage_limit_reached", "billing_hard_limit_reached", "quota_exceeded", "quota_exhausted", "credits_exhausted", "exceeded your current quota", "usage limit has been reached", "you have hit your usage limit"} {
		if strings.Contains(detail, marker) {
			return true
		}
	}
	return false
}

func astraSourceTestFailureReason(err error, message string) string {
	if strings.TrimSpace(message) == "No access token available" || (err != nil && strings.TrimSpace(err.Error()) == "No access token available") {
		return "source_probe_auth_failed"
	}
	if err != nil {
		message += "\n" + err.Error()
	}
	for _, code := range []string{"source_probe_auth_failed", "source_probe_rate_limited", "source_probe_quota_exhausted", "source_probe_unsupported", "target_probe_auth_failed", "target_probe_rate_limited", "target_probe_quota_exhausted", "target_probe_unsupported", "astra_rotation_proxy_unavailable", "astra_rotation_source_not_random"} {
		if strings.Contains(message, code) {
			return code
		}
	}
	return ""
}
