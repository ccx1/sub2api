package handler

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const sharedImportSchedulingThresholdKey = "account_scheduling_threshold"

func sharedImportDefaultSchedulingThreshold(credentials map[string]any) json.RawMessage {
	value, configured := credentials[sharedImportSchedulingThresholdKey]
	if !configured {
		return nil
	}
	raw, _ := json.Marshal(value)
	return raw
}

func sharedImportDefaultChatSessionID(extra map[string]any) *bool {
	if value, configured := extra[service.OpenAIChatSessionIDExtraKey].(bool); configured {
		return &value
	}
	return nil
}

func applySharedImportGatewayDefaults(input *service.SharedPoolAccountInput, defaults *sharedAccountImportDefaults, choices sharedImportDefaults) {
	_, explicitCredential := input.Credentials[sharedImportSchedulingThresholdKey]
	if len(input.AccountSchedulingThreshold) == 0 && !explicitCredential {
		if len(choices.AccountSchedulingThreshold) > 0 {
			input.AccountSchedulingThreshold = slices.Clone(choices.AccountSchedulingThreshold)
		} else if defaults != nil && slices.Contains(service.AllowedSchedulingThresholdPlatforms, input.Platform) {
			input.AccountSchedulingThreshold = slices.Clone(defaults.AccountSchedulingThreshold)
		}
	}
	if input.OpenAIChatSessionID == nil {
		if choices.OpenAIChatSessionID != nil {
			input.OpenAIChatSessionID = new(*choices.OpenAIChatSessionID)
		} else if defaults != nil && input.Platform == service.PlatformOpenAI && input.Type == service.AccountTypeAPIKey && defaults.OpenAIChatSessionID != nil {
			input.OpenAIChatSessionID = new(*defaults.OpenAIChatSessionID)
		}
	}
}

func applySharedImportSchedulingAndSession(input *service.SharedPoolAccountInput, defaults sharedImportDefaults, object map[string]any) error {
	input.AccountSchedulingThreshold = slices.Clone(defaults.AccountSchedulingThreshold)
	if value, exists := object[sharedImportSchedulingThresholdKey]; exists {
		raw, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("文件中的账号自动停调阈值无效")
		}
		input.AccountSchedulingThreshold = raw
	}
	if raw := sharedImportDefaultSchedulingThreshold(input.Credentials); len(raw) > 0 {
		input.AccountSchedulingThreshold = raw
	}
	if err := validateSharedImportThreshold(input); err != nil {
		return err
	}
	input.OpenAIChatSessionID = defaults.OpenAIChatSessionID
	extra, _ := object["extra"].(map[string]any)
	value, exists := extra[service.OpenAIChatSessionIDExtraKey]
	if !exists {
		value, exists = object[service.OpenAIChatSessionIDExtraKey]
	}
	if exists {
		enabled, valid := value.(bool)
		if !valid {
			return fmt.Errorf("文件中的 OpenAI 会话标识开关必须是布尔值")
		}
		input.OpenAIChatSessionID = &enabled
	}
	if input.OpenAIChatSessionID != nil && (input.Platform != service.PlatformOpenAI || input.Type != service.AccountTypeAPIKey) {
		return fmt.Errorf("OpenAI 会话标识开关仅适用于 OpenAI API Key 账号")
	}
	return nil
}

func validateSharedImportThreshold(input *service.SharedPoolAccountInput) error {
	if len(input.AccountSchedulingThreshold) == 0 {
		return nil
	}
	if !slices.Contains(service.AllowedSchedulingThresholdPlatforms, input.Platform) {
		return fmt.Errorf("当前平台不支持账号自动停调阈值")
	}
	var value any
	if err := json.Unmarshal(input.AccountSchedulingThreshold, &value); err != nil {
		return fmt.Errorf("文件中的账号自动停调阈值无效")
	}
	if value == nil {
		return nil
	}
	number, valid := value.(float64)
	if !valid || math.IsNaN(number) || math.IsInf(number, 0) || number < 1 || number > 100 || math.Trunc(number) != number {
		return fmt.Errorf("账号自动停调阈值必须为 1 至 100 的整数，或 null 跟随系统")
	}
	return nil
}
