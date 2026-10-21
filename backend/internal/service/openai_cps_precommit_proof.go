package service

import (
	"bytes"
	"context"
	"net/http"
	"strings"

	"github.com/tidwall/gjson"
)

type openAICPSReplayProof struct {
	Payload             []byte
	Headers             http.Header
	Code, Kind, Message string
	Status              int
}

type openAICPSPrecommitScan struct {
	line, data         []byte
	event              string
	semantic, terminal bool
	proof              *openAICPSReplayProof
}

func (s *openAICPSPrecommitScan) push(chunk []byte) {
	for len(chunk) > 0 {
		index := bytes.IndexByte(chunk, '\n')
		if index < 0 {
			s.line = append(s.line, chunk...)
			return
		}
		s.line = append(s.line, chunk[:index]...)
		line := bytes.TrimSuffix(s.line, []byte{'\r'})
		switch {
		case len(line) == 0:
			s.observe()
			s.data = nil
			s.event = ""
		case bytes.HasPrefix(line, []byte("event:")):
			s.event = string(bytes.TrimSpace(line[6:]))
		case bytes.HasPrefix(line, []byte("data:")):
			if len(s.data) > 0 {
				s.data = append(s.data, '\n')
			}
			s.data = append(s.data, bytes.TrimPrefix(line[5:], []byte{' '})...)
		}
		s.line = nil
		chunk = chunk[index+1:]
	}
}

func (s *openAICPSPrecommitScan) observe() {
	if !gjson.ValidBytes(s.data) {
		return
	}
	event := effectiveOpenAISSEEventType(s.data, s.event)
	if event == "" && gjson.GetBytes(s.data, "error").IsObject() {
		event = "error"
	}
	if openAICPSSemanticOutput(s.data, event) {
		s.semantic = true
		s.proof = nil
	}
	if event == "response.failed" || event == "error" {
		s.terminal = true
		if !s.semantic {
			s.proof = openAICPSFailureProof(s.data)
		}
	} else if openAIStreamEventTypeIsTerminal(event) {
		s.terminal = true
	}
}

func openAICPSSemanticOutput(payload []byte, event string) bool {
	if event == "error" || event == "response.failed" {
		return openAICPSResponseHasSemanticOutput(payload)
	}
	if openAIStreamDataStartsVisibleOutput(string(payload), event) {
		return true
	}
	if event == "response.refusal.done" && gjson.GetBytes(payload, "refusal").String() != "" {
		return true
	}
	if (event == "response.reasoning_text.done" || event == "response.reasoning_summary_text.done") && gjson.GetBytes(payload, "summary").String() != "" {
		return true
	}
	if event == "response.image_generation_call.partial_image" && gjson.GetBytes(payload, "partial_image").String() != "" {
		return true
	}
	if strings.HasSuffix(event, ".delta") && openAICPSNonemptySemantic(gjson.GetBytes(payload, "delta")) {
		return true
	}
	if strings.HasSuffix(event, ".done") {
		for _, field := range []string{"text", "arguments", "input", "output", "result", "refusal", "summary", "delta", "transcript", "data"} {
			if openAICPSNonemptySemantic(gjson.GetBytes(payload, field)) {
				return true
			}
		}
	}
	if usage, ok := extractOpenAICPSUsageFromJSONBytes(payload); ok && openAIUsageHasTokens(&usage) {
		return true
	}
	if strings.Contains(event, "_call.") && (strings.HasSuffix(event, ".in_progress") || strings.HasSuffix(event, ".searching") || strings.HasSuffix(event, ".executing") || strings.HasSuffix(event, ".interpreting") || strings.HasSuffix(event, ".completed") || strings.HasSuffix(event, ".failed")) {
		return true
	}
	for _, path := range []string{"item", "part"} {
		item := gjson.GetBytes(payload, path)
		if openAICPSItemHasSemanticOutput(item) {
			return true
		}
		if kind := item.Get("type").String(); kind == "function_call" || kind == "custom_tool_call" || kind == "web_search_call" || kind == "computer_call" || kind == "code_interpreter_call" || strings.HasSuffix(kind, "_call") && (event == "response.output_item.done" || event == "response.content_part.done") {
			return true
		}
	}
	return openAICPSResponseHasSemanticOutput(payload)
}

func openAICPSResponseHasSemanticOutput(payload []byte) bool {
	for _, path := range []string{"response.output", "output"} {
		for _, item := range gjson.GetBytes(payload, path).Array() {
			if openAICPSItemHasSemanticOutput(item) {
				return true
			}
		}
	}
	return false
}

// 终态中的输出与独立输出事件共用边界，未知工具调用也不能被当成未执行。
func openAICPSItemHasSemanticOutput(item gjson.Result) bool {
	if strings.HasSuffix(item.Get("type").String(), "_call") {
		return true
	}
	for _, field := range []string{"text", "refusal", "transcript", "arguments", "input", "result", "partial_image", "partial_image_b64"} {
		if openAICPSNonemptySemantic(item.Get(field)) {
			return true
		}
	}
	if item.Get("type").String() == "reasoning" && openAICPSNonemptySemantic(item.Get("summary")) {
		return true
	}
	for _, field := range []string{"content", "summary"} {
		for _, part := range item.Get(field).Array() {
			if openAICPSItemHasSemanticOutput(part) {
				return true
			}
		}
	}
	return false
}

func openAICPSNonemptySemantic(value gjson.Result) bool {
	switch value.Type {
	case gjson.String:
		return value.String() != ""
	case gjson.JSON:
		return value.Raw != "{}" && value.Raw != "[]"
	case gjson.Number, gjson.True, gjson.False:
		return true
	default:
		return false
	}
}

func openAICPSFailureProof(payload []byte) *openAICPSReplayProof {
	if usage, ok := extractOpenAICPSUsageFromJSONBytes(payload); ok && openAIUsageHasTokens(&usage) {
		return nil
	}
	if openAICPSResponseHasSemanticOutput(payload) {
		return nil
	}
	code := strings.ToLower(firstValidTrimmedGJSONString(payload, "response.error.code", "error.code", "code"))
	kind := strings.ToLower(firstValidTrimmedGJSONString(payload, "response.error.type", "error.type"))
	if code == "" {
		code = kind
	}
	category := ""
	switch code {
	case "server_is_overloaded", "slow_down":
		category = "capacity"
	case "websocket_connection_limit_reached":
		category = "connection"
	case "token_invalid", "token_invalidated", "token_expired", "token_revoked", "invalid_api_key", "authentication_error", "access_token_expired", "unauthorized", "account_banned", "account_deactivated", "account_disabled", "deactivated_workspace", "workspace_deactivated", "identity_verification_required":
		category = "account"
	case "usage_limit_reached", "workspace_owner_usage_limit_reached", "workspace_member_usage_limit_reached", "rate_limit_exceeded", "rate_limit_reached", "rate_limit_error", "quota_exhausted", "quota_exceeded", "insufficient_quota", "payment_required":
		category = "account"
	}
	if category == "" {
		return nil
	}
	message := extractOpenAISSEErrorMessage(payload)
	return &openAICPSReplayProof{Payload: append([]byte(nil), payload...), Code: code, Kind: category, Message: message, Status: openAICPSFailureStatus(payload, message)}
}

func openAICPSFailureStatus(payload []byte, message string) int {
	if status := openAICPSAccountErrorStatus(payload); status != 0 {
		return status
	}
	return openAIStreamFailureStatus(payload, message)
}

func openAICPSAccountErrorStatus(payload []byte) int {
	code := strings.ToLower(firstValidTrimmedGJSONString(payload, "response.error.code", "error.code", "code", "response.error.type", "error.type"))
	switch code {
	case "token_invalid", "token_invalidated", "token_expired", "token_revoked", "invalid_api_key", "authentication_error", "access_token_expired", "unauthorized":
		return http.StatusUnauthorized
	case "account_banned", "account_deactivated", "account_disabled", "deactivated_workspace", "workspace_deactivated", "identity_verification_required":
		return http.StatusForbidden
	case "usage_limit_reached", "workspace_owner_usage_limit_reached", "workspace_member_usage_limit_reached", "rate_limit_exceeded", "rate_limit_reached", "rate_limit_error", "quota_exhausted", "quota_exceeded", "insufficient_quota", "payment_required":
		return http.StatusTooManyRequests
	default:
		return 0
	}
}

func (s *OpenAIGatewayService) handleOpenAICPSFailureAccountSideEffects(ctx context.Context, account *Account, model string, headers http.Header, payload []byte) bool {
	if s.handleOpenAIWSFailureAccountSideEffects(ctx, account, model, headers, payload) {
		return true
	}
	status := openAICPSAccountErrorStatus(payload)
	if status == 0 {
		return false
	}
	if status == http.StatusTooManyRequests {
		headers = openAIWSSemantic429Headers(account, model, headers)
	}
	s.handleOpenAIAccountUpstreamError(ctx, account, status, headers, payload, model)
	return true
}
