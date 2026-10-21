package handler

import "github.com/Wei-Shaw/sub2api/internal/service"

func sharedImportTimezone(extra map[string]any) string {
	value, _ := extra["openai_request_timezone"].(string)
	return value
}

func applySharedImportTimezone(input *service.SharedPoolAccountInput, defaults sharedImportDefaults, object map[string]any) error {
	if input.Platform == service.PlatformOpenAI {
		input.OpenAIRequestTimezone = defaults.OpenAIRequestTimezone
	}
	if extra, ok := object["extra"].(map[string]any); ok {
		if raw, exists := extra["openai_request_timezone"]; exists {
			if err := service.ValidateOpenAIRequestTimezoneExtra(input.Platform, map[string]any{"openai_request_timezone": raw}); err != nil {
				return err
			}
			if value, ok := raw.(string); ok {
				input.OpenAIRequestTimezone = &value
			}
		}
	}
	return nil
}
