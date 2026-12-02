package service

import (
	"net/http"
	"strings"

	"github.com/tidwall/gjson"
)

// IsUpstreamContextRejection inspects only error fields, never echoed input.
// Auth, permission and rate-limit responses retain their provider attribution.
func IsUpstreamContextRejection(status int, body []byte) bool {
	if status != 400 && status != 413 && status != 422 && status != 502 {
		return false
	}
	if !gjson.ValidBytes(body) {
		return false
	}
	if explicitContextWindowError(body) {
		return true
	}
	var fields []string
	for _, path := range []string{"error.code", "error.type", "error.message", "response.error.code", "response.error.type", "response.error.message"} {
		if value := gjson.GetBytes(body, path); value.Type == gjson.String {
			fields = append(fields, value.String())
		}
	}
	message := strings.Join(fields, " ")
	return IsOpsContextLimitRejection(status, 0, message) ||
		(status != http.StatusBadGateway && isOpenAIContextWindowError(message, nil))
}

// 仅检查结构化错误，不根据回显的输入或生成内容判断可重试性。
func explicitContextWindowError(body []byte) bool {
	if !gjson.ValidBytes(body) {
		return false
	}
	err := gjson.GetBytes(body, "response.error")
	if !err.IsObject() {
		err = gjson.GetBytes(body, "error")
	}
	if !err.IsObject() && gjson.GetBytes(body, "type").String() == "error" {
		err = gjson.ParseBytes(body)
	}
	if !err.IsObject() {
		return false
	}
	for _, key := range []string{"code", "type"} {
		switch err.Get(key).String() {
		case "context_length_exceeded", "context_too_large":
			return true
		}
	}
	for _, key := range []string{"code", "type"} {
		switch err.Get(key).String() {
		case "", "error", "server_error", "upstream_error", "invalid_request_error":
		default:
			return false
		}
	}
	return strings.EqualFold(strings.TrimSpace(err.Get("message").String()),
		"Your input exceeds the context window of this model. Please adjust your input and try again.")
}
