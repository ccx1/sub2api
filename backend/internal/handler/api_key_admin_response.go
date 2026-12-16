package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func userAPIKeyResponse(c *gin.Context, key *service.APIKey) any {
	if role, ok := middleware.GetUserRoleFromContext(c); ok && role == service.RoleAdmin {
		return dto.APIKeyFromServiceAdmin(key).Localized(c.GetHeader("Accept-Language"))
	}
	return dto.APIKeyFromService(key).Localized(c.GetHeader("Accept-Language"))
}
