package handler

import (
	"encoding/json"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func applySharedImportRPMLimit(input *service.SharedPoolAccountInput, defaults sharedImportDefaults, object map[string]any) error {
	if input.Platform != service.PlatformOpenAI || input.Type != service.AccountTypeOAuth {
		return nil
	}
	input.OpenAIRPMLimit = defaults.OpenAIRPMLimit
	extra, _ := object["extra"].(map[string]any)
	if raw, exists := extra["base_rpm"]; exists {
		number, ok := raw.(json.Number)
		if !ok {
			return sharedImportInvalid("invalid OpenAI RPM")
		}
		limit, err := strconv.Atoi(number.String())
		if err != nil {
			return err
		}
		input.OpenAIRPMLimit = &limit
	}
	if input.OpenAIRPMLimit != nil {
		return service.ValidateOpenAIRPMLimit(*input.OpenAIRPMLimit)
	}
	return nil
}
