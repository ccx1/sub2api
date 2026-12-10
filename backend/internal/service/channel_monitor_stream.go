package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/tidwall/gjson"
)

func providerSupportsStreamProbe(provider string) bool {
	return isOpenAICompatibleChatProvider(provider)
}

func monitorStreamProbe(provider string, opts *CheckOptions, body []byte) bool {
	if !providerSupportsStreamProbe(provider) {
		return false
	}
	if bodyOverrideMode(opts) == MonitorBodyOverrideModeReplace {
		return (opts != nil && opts.Stream) || gjson.GetBytes(body, "stream").Bool()
	}
	return opts != nil && opts.Stream
}

func applyStreamProbeFlag(provider string, body []byte, opts *CheckOptions) ([]byte, error) {
	if opts == nil || !opts.Stream || !providerSupportsStreamProbe(provider) {
		return body, nil
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("unmarshal body for stream probe: %w", err)
	}
	payload["stream"] = true
	return json.Marshal(payload)
}

// 错误只暴露固定枚举，不能把流中的凭据或用户内容写入探测日志。
func monitorStreamPayloadError(payload gjson.Result) error {
	switch payload.Get("type").String() {
	case "error", "response.failed", "response.incomplete", "response.cancelled":
		return errors.New("stream probe: unsuccessful_terminal")
	}
	for _, path := range []string{"error", "response.error"} {
		if value := payload.Get(path); value.Exists() && value.Type != gjson.Null {
			return errors.New("stream probe: upstream_error")
		}
	}
	for _, path := range []string{"status", "response.status"} {
		switch payload.Get(path).String() {
		case "failed", "incomplete", "cancelled":
			return errors.New("stream probe: unsuccessful_terminal")
		}
	}
	return nil
}

func validateMonitorStreamJSON(apiMode string, data []byte) error {
	payload := gjson.ParseBytes(data)
	if !payload.IsObject() {
		return errors.New("stream probe: malformed_response")
	}
	if err := monitorStreamPayloadError(payload); err != nil {
		return err
	}
	if apiMode == MonitorAPIModeResponses {
		if status := payload.Get("status"); status.Exists() && status.String() != "completed" {
			return errors.New("stream probe: unsuccessful_terminal")
		}
		return nil
	}
	for _, choice := range payload.Get("choices").Array() {
		if reason := choice.Get("finish_reason"); reason.Exists() && reason.Type != gjson.Null && reason.String() != "stop" {
			return errors.New("stream probe: unsuccessful_terminal")
		}
	}
	return nil
}

// 只有完整帧和明确成功终态可判健康；EOF 残帧、错误和截断不能保留早先文本。
func extractMonitorSSEText(apiMode string, data []byte) (string, error) {
	if json.Valid(data) {
		return "", validateMonitorStreamJSON(apiMode, data)
	}
	state := monitorSSEState{apiMode: defaultAPIMode(apiMode)}
	var kind string
	var parts []string
	normalized := strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(normalized, "\n")
	for _, line := range lines[:len(lines)-1] {
		if line == "" {
			if len(parts) > 0 || kind != "" {
				if err := state.consume(kind, strings.Join(parts, "\n")); err != nil {
					return "", err
				}
			}
			kind, parts = "", nil
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			kind = value
		case "data":
			parts = append(parts, value)
		case "id", "retry":
		default:
			return "", errors.New("stream probe: malformed_event")
		}
	}
	if lines[len(lines)-1] != "" || len(parts) > 0 || kind != "" || !state.finished ||
		(state.apiMode == MonitorAPIModeChatCompletions && !state.done) {
		return "", errors.New("stream probe: incomplete_stream")
	}
	return state.text.String(), nil
}

type monitorSSEState struct {
	apiMode  string
	text     strings.Builder
	finished bool
	done     bool
}

func (s *monitorSSEState) consume(eventType, data string) error {
	if eventType == "error" || eventType == "response.failed" || eventType == "response.incomplete" || eventType == "response.cancelled" {
		return errors.New("stream probe: unsuccessful_terminal")
	}
	if data == "[DONE]" {
		if s.apiMode == MonitorAPIModeResponses || !s.finished || s.done {
			return errors.New("stream probe: incomplete_stream")
		}
		s.done = true
		return nil
	}
	if s.done || !gjson.Valid(data) || !gjson.Parse(data).IsObject() {
		return errors.New("stream probe: malformed_event")
	}
	payload := gjson.Parse(data)
	if err := monitorStreamPayloadError(payload); err != nil {
		return err
	}
	kind := payload.Get("type").String()
	if eventType != "" && kind != "" && eventType != kind {
		return errors.New("stream probe: malformed_event")
	}
	if s.apiMode == MonitorAPIModeResponses {
		return s.consumeResponse(eventType, kind, payload)
	}
	return s.consumeChat(payload)
}

func (s *monitorSSEState) consumeResponse(eventType, kind string, payload gjson.Result) error {
	if s.finished {
		return errors.New("stream probe: malformed_event")
	}
	if kind == "" {
		kind = eventType
	}
	if kind == "" {
		return errors.New("stream probe: malformed_event")
	}
	switch kind {
	case "response.output_text.delta":
		if payload.Get("delta").Type != gjson.String {
			return errors.New("stream probe: malformed_event")
		}
	case "response.completed", "response.done":
		response := payload.Get("response")
		if !response.IsObject() || (response.Get("status").Exists() && response.Get("status").String() != "completed") {
			return errors.New("stream probe: unsuccessful_terminal")
		}
		_, _ = s.text.WriteString(extractOpenAIResponsesText([]byte(response.Raw)))
		s.finished = true
	}
	return nil
}

func (s *monitorSSEState) consumeChat(payload gjson.Result) error {
	choices := payload.Get("choices")
	if !choices.IsArray() {
		return errors.New("stream probe: malformed_event")
	}
	if len(choices.Array()) == 0 {
		return nil
	}
	if len(choices.Array()) != 1 {
		return errors.New("stream probe: malformed_event")
	}
	choice := choices.Get("0")
	if !choice.IsObject() {
		return errors.New("stream probe: malformed_event")
	}
	if index := choice.Get("index"); index.Exists() && (index.Type != gjson.Number || index.Float() != 0) {
		return errors.New("stream probe: malformed_event")
	}
	if delta := choice.Get("delta.content"); delta.Exists() && delta.Type != gjson.Null {
		if delta.Type != gjson.String || s.finished {
			return errors.New("stream probe: malformed_event")
		}
		_, _ = s.text.WriteString(delta.String())
	}
	if reason := choice.Get("finish_reason"); reason.Exists() && reason.Type != gjson.Null {
		if reason.Type != gjson.String || reason.String() != "stop" || s.finished {
			return errors.New("stream probe: unsuccessful_terminal")
		}
		s.finished = true
	}
	return nil
}
