package handler

import (
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func applySharedImportImageInputModels(input *service.SharedPoolAccountInput, defaults sharedImportDefaults, object map[string]any) error {
	if input.Platform == service.PlatformOpenAI {
		input.ImageInputModels = defaults.ImageInputModels
	}
	extra, _ := object["extra"].(map[string]any)
	raw, exists := extra[service.ImageInputModelsExtraKey]
	if !exists {
		raw, exists = object[service.ImageInputModelsExtraKey]
	}
	if !exists {
		return nil
	}
	if input.Platform != service.PlatformOpenAI {
		return fmt.Errorf("共享池图像模型声明仅适用于 OpenAI")
	}
	values, ok := raw.([]any)
	if !ok {
		return fmt.Errorf("图像模型声明必须是字符串数组")
	}
	names := make([]string, 0, len(values))
	seen := make(map[string]bool)
	for _, value := range values {
		name, ok := value.(string)
		if !ok {
			return fmt.Errorf("图像模型声明必须是字符串数组")
		}
		name = strings.TrimSpace(name)
		key := strings.ToLower(name)
		if name != "" && !seen[key] {
			names = append(names, name)
			seen[key] = true
		}
	}
	input.ImageInputModels = &names
	return nil
}
