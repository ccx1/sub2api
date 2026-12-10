package handler

import (
	"context"
	"errors"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 查到的响应归属仅用于固定已授权组，后续原 owner/account 检查仍完整执行。
func (h *GatewayHandler) apiKeyContinuationGroup(ctx context.Context, key *service.APIKey, responseID string) (int64, error) {
	groups, err := h.apiKeyService.ModelListingGroups(ctx, key, nil)
	if err != nil {
		return 0, err
	}
	var selected int64
	for _, candidate := range groups {
		id := candidate.Group.ID
		owned := false
		if h.openAIGatewayService != nil {
			owned, err = h.openAIGatewayService.ValidateOpenAIHTTPResponseOwner(ctx, id, responseID, key.UserID, key.ID)
			if err != nil {
				return 0, err
			}
		}
		if !owned && h.geminiCompatService != nil {
			owned, err = h.geminiCompatService.APIKeyOwnsGeminiResponse(ctx, key, id, responseID)
			if err != nil && !errors.Is(err, service.ErrGeminiResponsesStateNotFound) {
				return 0, err
			}
		}
		if !owned {
			continue
		}
		if selected != 0 && selected != id {
			return 0, infraerrors.Forbidden("RESPONSE_GROUP_AMBIGUOUS", "Response group cannot be confirmed")
		}
		selected = id
	}
	if selected == 0 {
		return 0, infraerrors.NotFound("previous_response_not_found", "Previous response was not found in an authorized group")
	}
	return selected, nil
}
