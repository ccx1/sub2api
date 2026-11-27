package handler

import (
	"encoding/json"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func applySharedImportImageSizes(input *service.SharedPoolAccountInput, defaults sharedImportDefaults, object map[string]any) error {
	if input.Platform == service.PlatformOpenAI {
		input.OpenAIImageSizeTiers = defaults.OpenAIImageSizeTiers
	}
	extra, _ := object["extra"].(map[string]any)
	raw, exists := extra[service.AccountExtraOpenAIImageSizeTiers]
	if !exists {
		return nil
	}
	if input.Platform != service.PlatformOpenAI {
		return fmt.Errorf("生图尺寸档位仅适用于 OpenAI")
	}
	if err := service.ValidateOpenAIImageSizeTiersExtra(map[string]any{service.AccountExtraOpenAIImageSizeTiers: raw}); err != nil {
		return err
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	var values []string
	if err := json.Unmarshal(data, &values); err != nil {
		return err
	}
	input.OpenAIImageSizeTiers = &values
	return nil
}
