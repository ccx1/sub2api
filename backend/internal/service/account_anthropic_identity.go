package service

import infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"

func validateAnthropicStripIdentityExtra(platform, accountType string, extra map[string]any) error {
	raw, exists := extra[anthropicStripClaudeCodeIdentityExtraKey]
	if !exists || raw == nil {
		return nil
	}
	if _, ok := raw.(bool); !ok || platform != PlatformAnthropic || accountType != AccountTypeAPIKey {
		return infraerrors.BadRequest("INVALID_ANTHROPIC_STRIP_IDENTITY", "抹除 Claude Code 身份仅支持 Anthropic API Key 账号，配置必须为布尔值")
	}
	return nil
}
