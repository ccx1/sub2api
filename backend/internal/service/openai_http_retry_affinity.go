package service

import (
	"net/http"
	"strings"

	"github.com/tidwall/gjson"
)

const OpenAIUpstreamCapacityCode GatewayFailureReason = "upstream_capacity_exhausted"

func usesOpenAIOAuthRetryAffinity(account *Account) bool {
	return account != nil && account.IsOpenAIOAuth() && !account.IsExcelOAuth() && !account.IsExcelBPSEnabled() &&
		!account.IsSIWCEnabled() && !account.IsCopilotSDKEnabled() && !account.IsOpenAICPSModeEnabled() &&
		!account.IsVM2APIExecution() && !account.IsShadow() && !account.IsOpenAIPassthroughEnabled() && !accountHasPrismBrowser(account)
}

func isOpenAIWrappedConcurrency401(account *Account, status int, body []byte) bool {
	if !usesOpenAIOAuthRetryAffinity(account) || status != 401 {
		return false
	}
	provider := gjson.GetBytes(body, "error")
	if provider.Get("code").String() != "" || provider.Get("message").Type != gjson.String {
		return false
	}
	message := strings.ToLower(strings.TrimSpace(provider.Get("message").String()))
	inner, wrapped := strings.CutPrefix(message, "authentication failed (status=503):")
	if !wrapped {
		return false
	}
	inner = strings.TrimSpace(inner)
	if gjson.Valid(inner) {
		reason := gjson.Get(inner, "error")
		return reason.Type == gjson.String && strings.EqualFold(strings.TrimSpace(reason.String()), "too many concurrent requests")
	}
	return inner == "too many concurrent requests"
}

// 仅原始 HTTP 文本响应参与暂态原账号重试；特殊执行器仍沿各自合同。
func (s *OpenAIGatewayService) newOpenAIHTTPAccountFailoverError(account *Account, status int, headers http.Header, body []byte, message string, disable, retry bool) *UpstreamFailoverError {
	failure := s.newOpenAIAccountFailoverError(account, status, headers, body, message, disable, retry)
	if disable || !usesOpenAIOAuthRetryAffinity(account) || failure.Scope != "" {
		return failure
	}
	if isOpenAIWrappedConcurrency401(account, status, body) {
		failure.Reason = OpenAIUpstreamCapacityCode
		failure.ClientStatusCode = http.StatusServiceUnavailable
		failure.ClientMessage = openAICapacityShedClientMessage(message, body)
	} else {
		switch status {
		case 500, 502, 503, 504, 520, 521, 522, 523, 524:
		case 529:
			if !failure.RequestScopedTransient {
				return failure
			}
		default:
			return failure
		}
	}
	failure.Scope, failure.RequestScopedTransient, failure.RetryableOnSameAccount = GatewayFailureScopeRequest, true, true
	return failure
}
