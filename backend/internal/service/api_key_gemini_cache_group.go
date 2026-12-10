package service

import (
	"context"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

func (s *APIKeyService) SetGeminiCacheGroupResolver(resolve func(context.Context, *APIKey, string) (int64, error)) {
	s.geminiCacheGroup = resolve
}

// 资源归属先确定组；价格和负载不能改变已创建缓存的计费与账号身份。
func (s *APIKeyService) SelectGeminiCacheGroup(ctx context.Context, key *APIKey, name string) (*APIKey, error) {
	if s == nil || s.geminiCacheGroup == nil {
		return nil, ErrAPIKeyGroupPolicyUnavailable
	}
	id, err := s.geminiCacheGroup(ctx, key, name)
	if err != nil {
		return nil, err
	}
	selected, err := s.PinAPIKeyGroup(ctx, key, id)
	if err != nil {
		return nil, err
	}
	if selected.Group.Platform != PlatformGemini {
		return nil, ErrGeminiCachedContentNotFound
	}
	if !selected.Group.IsSubscriptionType() && !IsExclusivePrivateRequest(selected) {
		selected.AgentPricing, err = s.CaptureAgentBillingTerms(ctx, selected.UserID, id)
	}
	return selected, err
}

// GeminiCacheGroupRequestName 仅提取资源名，不读请求流或修改请求体。
func GeminiCacheGroupRequestName(resourceID string, body []byte) (string, error) {
	name := strings.TrimSpace(resourceID)
	if name == "" {
		ref, err := FindGeminiCachedContentReference(body)
		if err != nil {
			return "", infraerrors.BadRequest("INVALID_CACHED_CONTENT_REFERENCE", err.Error())
		}
		if ref == nil {
			return "", nil
		}
		name = ref.Name
	}
	id, valid := ParseGeminiCachedContentPublicID(name)
	if !valid {
		return "", ErrGeminiCachedContentNotFound
	}
	return GeminiCachedContentNamePrefix + id, nil
}

// APIKeyGroupForCachedContent 不透露账号或上游资源名；最终 Resolve 仍重验归属与期限。
func (s *GeminiCachedContentService) APIKeyGroupForCachedContent(ctx context.Context, key *APIKey, name string) (int64, error) {
	if !s.Enabled() || s.repo == nil {
		return 0, ErrAPIKeyGroupPolicyUnavailable
	}
	if key == nil || key.ID <= 0 || key.UserID <= 0 || key.User == nil || key.User.ID != key.UserID {
		return 0, ErrGeminiCachedContentNotFound
	}
	id, valid := ParseGeminiCachedContentPublicID(name)
	if !valid {
		return 0, ErrGeminiCachedContentNotFound
	}
	record, err := s.repo.GetForOwner(ctx, key.ID, id)
	if err != nil {
		return 0, err
	}
	if record == nil || record.APIKeyID != key.ID || record.UserID != key.UserID ||
		record.GroupID <= 0 || !record.ExpireTime.After(s.now()) {
		return 0, ErrGeminiCachedContentNotFound
	}
	return record.GroupID, nil
}
