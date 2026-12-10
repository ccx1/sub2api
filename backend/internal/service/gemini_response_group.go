package service

import (
	"context"

	"github.com/gin-gonic/gin"
)

func (s *GeminiMessagesCompatService) APIKeyOwnsGeminiResponse(ctx context.Context, key *APIKey, groupID int64, responseID string) (bool, error) {
	if s == nil || key == nil { return false, ErrGeminiResponsesStateNotFound }
	groupKey := *key
	groupKey.GroupID = &groupID
	request := &gin.Context{Keys: map[string]any{"api_key": &groupKey}}
	_, err := s.loadGeminiResponsesState(ctx, request, responseID)
	return err == nil, err
}
