package service

import (
	"context"
	"net/url"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
)

const SettingKeyOAuthAddressPrefix = "oauth_address_policy."

type OAuthAddressHistory struct {
	URL    string `json:"url"`
	UsedAt string `json:"used_at"`
}

type OAuthAddressEndpoint struct {
	Key        string                `json:"key"`
	Platform   string                `json:"platform"`
	DefaultURL string                `json:"default_url"`
	CurrentURL string                `json:"current_url"`
	Configured bool                  `json:"configured"`
	History    []OAuthAddressHistory `json:"history"`
}

type OAuthAddressPolicy struct {
	Endpoints []OAuthAddressEndpoint `json:"endpoints"`
}

func oauthAddressCatalog() []OAuthAddressEndpoint {
	return []OAuthAddressEndpoint{
		{Key: "anthropic.messages", Platform: "anthropic", DefaultURL: claudeAPIURL},
		{Key: "anthropic.count_tokens", Platform: "anthropic", DefaultURL: claudeAPICountTokensURL},
		{Key: "openai.responses", Platform: "openai", DefaultURL: chatgptCodexURL},
		{Key: "gemini.code_assist.stream", Platform: "gemini", DefaultURL: "https://cloudcode-pa.googleapis.com/v1internal:streamGenerateContent?alt=sse"},
		{Key: "gemini.ai_studio.generate", Platform: "gemini", DefaultURL: "https://generativelanguage.googleapis.com/v1beta/models/{model}:generateContent"},
		{Key: "gemini.ai_studio.stream", Platform: "gemini", DefaultURL: "https://generativelanguage.googleapis.com/v1beta/models/{model}:streamGenerateContent?alt=sse"},
		{Key: "gemini.ai_studio.count_tokens", Platform: "gemini", DefaultURL: "https://generativelanguage.googleapis.com/v1beta/models/{model}:countTokens"},
		{Key: "antigravity.stream", Platform: "antigravity", DefaultURL: "https://cloudcode-pa.googleapis.com/v1internal:streamGenerateContent?alt=sse"},
		{Key: "grok.responses", Platform: "grok", DefaultURL: "https://cli-chat-proxy.grok.com/v1/responses"},
		{Key: "grok.chat_completions", Platform: "grok", DefaultURL: "https://cli-chat-proxy.grok.com/v1/chat/completions"},
	}
}

func (s *SettingService) oauthAddressDefinition(ctx context.Context, key string) (OAuthAddressEndpoint, error) {
	for _, endpoint := range oauthAddressCatalog() {
		if endpoint.Key != key {
			continue
		}
		if endpoint.Platform == "grok" {
			base := s.GetGrokDefaultBaseURL(ctx)
			suffix := "/responses"
			if key == "grok.chat_completions" {
				suffix = "/chat/completions"
			}
			endpoint.DefaultURL = strings.TrimRight(base, "/") + suffix
		}
		if endpoint.Platform == "antigravity" {
			if base := resolveAntigravityForwardBaseURL(nil); base != "" {
				endpoint.DefaultURL = base + strings.TrimPrefix(endpoint.DefaultURL, "https://cloudcode-pa.googleapis.com")
			}
		}
		endpoint.CurrentURL = endpoint.DefaultURL
		endpoint.History = []OAuthAddressHistory{}
		return endpoint, nil
	}
	return OAuthAddressEndpoint{}, infraerrors.BadRequest("INVALID_OAUTH_ADDRESS_KEY", "不支持的 OAuth 地址配置项")
}

func (s *SettingService) validateOAuthAddress(key, raw string) error {
	if raw == "" {
		return nil
	}
	invalid := func() error {
		return infraerrors.BadRequest("INVALID_OAUTH_ADDRESS", "请填写符合出站安全策略的完整 HTTP(S) 地址；模型地址需保留 {model} 占位符")
	}
	if len(raw) > 4096 || strings.ContainsAny(raw, " \t\r\n") {
		return invalid()
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User != nil || parsed.Fragment != "" || parsed.Opaque != "" || parsed.Path == "" || parsed.Path == "/" {
		return invalid()
	}
	if strings.HasPrefix(key, "gemini.ai_studio.") {
		if strings.Count(raw, "{model}") != 1 || !strings.Contains(parsed.Path, "{model}") {
			return invalid()
		}
		raw = strings.ReplaceAll(raw, "{model}", "model")
	}
	if strings.ContainsAny(raw, "{}") {
		return invalid()
	}
	allowHTTP := s != nil && s.cfg != nil && s.cfg.Security.URLAllowlist.AllowInsecureHTTP
	if s != nil && s.cfg != nil && s.cfg.Security.URLAllowlist.Enabled {
		_, err = urlvalidator.ValidateHTTPSURL(raw, urlvalidator.ValidationOptions{
			AllowedHosts: s.cfg.Security.URLAllowlist.UpstreamHosts, RequireAllowlist: true,
			AllowPrivate: s.cfg.Security.URLAllowlist.AllowPrivateHosts,
		})
	} else {
		_, err = urlvalidator.ValidateURLFormat(raw, allowHTTP)
	}
	if err != nil {
		return invalid()
	}
	return nil
}
