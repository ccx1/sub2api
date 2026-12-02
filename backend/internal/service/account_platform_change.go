package service

import (
	"context"
	"maps"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type accountPlatformChangeKey struct{}
type AccountPlatformChangeVersion struct {
	Platform, Type string
	UpdatedAt      time.Time
}

func WithAccountPlatformChangeVersion(ctx context.Context, expected *AccountPlatformChangeVersion) context.Context {
	return context.WithValue(ctx, accountPlatformChangeKey{}, expected)
}

func AccountPlatformChangeFromContext(ctx context.Context) *AccountPlatformChangeVersion {
	v, _ := ctx.Value(accountPlatformChangeKey{}).(*AccountPlatformChangeVersion)
	return v
}

// 保留账号级代理、TLS、保护、配额与成本；清除旧供应商协议/观测/票据运行态。
func AccountPlatformPortableExtra(extra map[string]any) map[string]any {
	out := maps.Clone(extra)
	for key := range out {
		for _, prefix := range []string{"openai_", "grok_", "gemini_", "antigravity_", "claude_", "qwen_", "excel_", "prism_", "upstream_model_", "ollama_cloud_usage", "opencode_go_usage", "domestic_route_"} {
			if strings.HasPrefix(key, prefix) {
				delete(out, key)
				break
			}
		}
	}
	delete(out, "cache_ttl_billing_from_request")
	delete(out, "probe_penalty")
	return out
}

func prepareVertexAuthModeUpdate(current *Account, input *UpdateAccountInput) error {
	if current.Type != AccountTypeServiceAccount || current.Platform != PlatformGemini && current.Platform != PlatformAnthropic {
		return nil
	}
	mode, explicit := input.Credentials["auth_mode"]
	if !explicit {
		mode = current.Credentials["auth_mode"]
	}
	if mode == nil && !explicit {
		return nil
	}
	value, ok := mode.(string)
	if !ok || strings.TrimSpace(value) != vertexAuthModeAPIKey && strings.TrimSpace(value) != "service_account" {
		return infraerrors.BadRequest("INVALID_VERTEX_AUTH_MODE", "unsupported Vertex authentication mode")
	}
	platform := current.Platform
	if input.Platform != "" {
		platform = input.Platform
	}
	if strings.TrimSpace(value) == vertexAuthModeAPIKey && platform != PlatformGemini {
		return infraerrors.BadRequest("ACCOUNT_PLATFORM_BOUND", "Vertex API key authentication requires Gemini")
	}
	if !explicit && len(input.Credentials) > 0 {
		input.Credentials = maps.Clone(input.Credentials)
		input.Credentials["auth_mode"] = mode
	}
	return nil
}

func (s *adminServiceImpl) prepareAccountPlatformChange(ctx context.Context, current *Account, input *UpdateAccountInput) (*Account, error) {
	if !domain.IsConcretePlatform(input.Platform) || input.Platform == PlatformAntigravity {
		return nil, infraerrors.BadRequest("INVALID_ACCOUNT_PLATFORM", "unsupported target platform")
	}
	compatible := current.Type == AccountTypeAPIKey || current.Type == AccountTypeServiceAccount && (current.Platform == PlatformGemini || current.Platform == PlatformAnthropic) && (input.Platform == PlatformGemini || input.Platform == PlatformAnthropic)
	if current.IsShadow() || current.IsVM2APIExecution() || current.IsExcelBPSEnabled() || current.IsOpenAIAgentIdentity() || current.SharedPoolSettlement != nil || ExclusiveAccountSelected(current) || !compatible || input.Type != "" && input.Type != current.Type {
		return nil, infraerrors.BadRequest("ACCOUNT_PLATFORM_BOUND", "this account credential or execution mode cannot change platform")
	}
	shadows, err := s.accountRepo.ListShadowsByParent(ctx, current.ID)
	if err != nil {
		return nil, err
	}
	if len(shadows) > 0 {
		return nil, infraerrors.BadRequest("ACCOUNT_PLATFORM_BOUND", "remove dependent shadow accounts before changing platform")
	}
	groups := current.GroupIDs
	if input.GroupIDs != nil {
		groups = *input.GroupIDs
	}
	kept := make([]int64, 0, len(groups))
	for _, id := range groups {
		if s.groupRepo == nil {
			return nil, infraerrors.ServiceUnavailable("ACCOUNT_PLATFORM_GROUP", "group validation unavailable")
		}
		group, err := s.groupRepo.GetByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if group.Platform != input.Platform && group.Platform != PlatformComposite {
			if input.GroupIDs != nil {
				return nil, infraerrors.BadRequest("ACCOUNT_PLATFORM_GROUP", "group incompatible with target platform")
			}
			continue
		}
		kept = append(kept, id)
	}
	input.GroupIDs = &kept
	next := *current
	next.Platform, next.Extra = input.Platform, AccountPlatformPortableExtra(current.Extra)
	if !imageInputModelsPlatform(next.Platform) {
		delete(next.Extra, imageInputModelsExtraKey)
	}
	next.GroupIDs = kept
	next.RateLimitedAt, next.RateLimitResetAt, next.OverloadUntil = nil, nil, nil
	next.TempUnschedulableUntil, next.TempUnschedulableReason = nil, ""
	next.SessionWindowStart, next.SessionWindowEnd, next.SessionWindowStatus = nil, nil, ""
	next.Credentials = map[string]any{}
	keys := []string{"api_key", "base_url"}
	if current.Type == AccountTypeServiceAccount {
		keys = []string{"auth_mode", "api_key", "service_account_json", "service_account", "private_key", "project_id", "client_email", "location", "vertex_location", "tier_id"}
	}
	for _, key := range keys {
		if value, ok := current.Credentials[key]; ok {
			next.Credentials[key] = value
		}
	}
	if input.Credentials != nil {
		portable := map[string]any{}
		for _, key := range keys {
			if value, ok := input.Credentials[key]; ok {
				portable[key] = value
			}
		}
		input.Credentials = portable
	}
	if input.Extra != nil {
		input.Extra, err = platformExplicitModelCapabilities(&next, input.Extra)
		if err != nil {
			return nil, err
		}
	}
	return &next, nil
}

// 供应商切换仍清除旧协议配置，仅恢复已按目标身份验证的显式模型能力。
func platformExplicitModelCapabilities(target *Account, original map[string]any) (map[string]any, error) {
	patch := make(map[string]any, 2)
	for _, key := range []string{imageInputModelsExtraKey, chatReasoningContentExtraKey} {
		if value, exists := original[key]; exists {
			patch[key] = value
		}
	}
	if err := validateAccountModelCapabilities(target, patch); err != nil {
		return nil, err
	}
	portable := AccountPlatformPortableExtra(original)
	maps.Copy(portable, patch)
	return portable, nil
}
