package handler

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (h *GatewayHandler) apiKeyGeminiCacheGroup(ctx context.Context, key *service.APIKey, name string) (int64, error) {
	if h == nil || h.geminiCachedContentService == nil {
		return 0, service.ErrAPIKeyGroupPolicyUnavailable
	}
	return h.geminiCachedContentService.APIKeyGroupForCachedContent(ctx, key, name)
}
