package service

import (
	"fmt"
	"strings"
)

// anthropicUpstreamTargetURL 复用原生协议的版本感知路径，防止第三方凭据回落官方域名。
func (s *GatewayService) anthropicUpstreamTargetURL(account *Account, path string) (string, error) {
	if account == nil {
		return "", fmt.Errorf("account is nil")
	}
	if protocolBase := strings.TrimSpace(account.GetAnthropicProtocolBaseURL()); protocolBase != "" {
		validated, err := s.validateUpstreamBaseURL(protocolBase)
		if err != nil {
			return "", err
		}
		target := nativeAnthropicMessagesURL(account, validated)
		if path == "/v1/messages/count_tokens" {
			target += "/count_tokens"
		}
		return target, nil
	}
	if account.Platform != PlatformAnthropic && strings.TrimSpace(account.GetCredential("base_url")) == "" {
		return "", fmt.Errorf("account %d (%s) has no anthropic base url and cannot default to api.anthropic.com", account.ID, account.Platform)
	}
	base := account.GetBaseURL()
	if base == "" {
		return "", nil
	}
	validated, err := s.validateUpstreamBaseURL(base)
	if err != nil {
		return "", err
	}
	if path == "/v1/messages" {
		return buildAnthropicMessagesURL(validated), nil
	}
	return validated + path + "?beta=true", nil
}
