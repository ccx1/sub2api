package handler

import (
	"fmt"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func sharedImportCodexRequestCompression(extra map[string]any) *bool {
	if enabled, configured := extra["codex_request_compression"].(bool); configured {
		return new(enabled)
	}
	return nil
}

func applySharedImportFileCodexRequestCompression(input *service.SharedPoolAccountInput, defaults sharedImportDefaults, object map[string]any) error {
	extra, _ := object["extra"].(map[string]any)
	value, exists := extra["codex_request_compression"]
	if !exists {
		value, exists = object["codex_request_compression"]
	}
	if exists {
		enabled, valid := value.(bool)
		if !valid {
			return fmt.Errorf("文件中的 Codex 请求压缩开关必须是布尔值")
		}
		input.CodexRequestCompression = new(enabled)
	} else if input.Platform == service.PlatformOpenAI && input.Type == service.AccountTypeOAuth {
		input.CodexRequestCompression = defaults.CodexRequestCompression
	}
	if input.CodexRequestCompression != nil && (input.Platform != service.PlatformOpenAI || input.Type != service.AccountTypeOAuth) {
		return fmt.Errorf("Codex 请求压缩仅适用于 OpenAI OAuth 共享账号")
	}
	return nil
}
