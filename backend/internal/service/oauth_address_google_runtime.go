package service

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
)

func ProvideGeminiMessagesCompatService(
	accountRepo AccountRepository,
	groupRepo GroupRepository,
	cache GatewayCache,
	schedulerSnapshot *SchedulerSnapshotService,
	tokenProvider *GeminiTokenProvider,
	rateLimitService *RateLimitService,
	httpUpstream HTTPUpstream,
	antigravityGatewayService *AntigravityGatewayService,
	cfg *config.Config,
	settings *SettingService,
	openAI *OpenAIGatewayService,
) *GeminiMessagesCompatService {
	svc := NewGeminiMessagesCompatService(accountRepo, groupRepo, cache, schedulerSnapshot,
		tokenProvider, rateLimitService, httpUpstream, antigravityGatewayService, cfg)
	svc.SetOAuthAddressSettings(settings)
	svc.upstreamBridge = openAI
	return svc
}

type geminiOAuthAddressInput struct {
	account    *Account
	fallback   string
	model      string
	action     string
	codeAssist bool
}

func (s *GeminiMessagesCompatService) SetOAuthAddressSettings(settings *SettingService) {
	if s != nil {
		s.settingService = settings
	}
}

func resolveGeminiOAuthAddress(ctx context.Context, settings *SettingService, input geminiOAuthAddressInput) (string, error) {
	if input.account == nil || input.account.Type != AccountTypeOAuth ||
		strings.TrimSpace(input.account.GetCredential("base_url")) != "" {
		return input.fallback, nil
	}
	key := "gemini.ai_studio."
	if input.codeAssist {
		key = "gemini.code_assist."
	}
	switch input.action {
	case "generateContent":
		key += "generate"
	case "streamGenerateContent":
		key += "stream"
	case "countTokens":
		key += "count_tokens"
	default:
		return "", errors.New("unsupported Gemini OAuth action")
	}
	resolved, err := settings.ResolveOAuthAddress(ctx, key, input.fallback)
	if err != nil || resolved == input.fallback || input.codeAssist {
		return resolved, err
	}
	model := strings.TrimSpace(input.model)
	if err := validateUpstreamPathSegment("gemini model", model); err != nil {
		return "", err
	}
	if strings.Count(resolved, "{model}") != 1 {
		return "", errors.New("Gemini OAuth address must contain one model placeholder")
	}
	return strings.Replace(resolved, "{model}", model, 1), nil
}

func newAntigravityOAuthRequest(p antigravityRetryLoopParams, baseURL string, body []byte) (*http.Request, error) {
	req, err := antigravity.NewAPIRequestWithURL(p.ctx, baseURL, p.action, p.accessToken, body)
	if err != nil || p.account == nil || p.account.Type != AccountTypeOAuth {
		return req, err
	}
	key := "antigravity.generate"
	if p.action == "streamGenerateContent" {
		key = "antigravity.stream"
	} else if p.action != "generateContent" {
		return req, nil
	}
	target, err := p.settingService.ResolveOAuthAddress(p.ctx, key, req.URL.String())
	if err != nil {
		return nil, err
	}
	endpoint, err := http.NewRequestWithContext(p.ctx, http.MethodPost, target, nil)
	if err != nil {
		return nil, err
	}
	req.URL, req.Host = endpoint.URL, endpoint.Host
	return req, nil
}
