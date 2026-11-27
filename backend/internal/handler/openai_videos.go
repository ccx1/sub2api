package handler

import (
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *OpenAIGatewayHandler) TryOpenAIVideoGeneration(c *gin.Context) bool {
	key, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || key == nil || h == nil || h.gatewayService == nil || !service.GroupAllowsImageGeneration(key.Group) {
		return false
	}
	platform := service.PlatformFromAPIKey(key)
	if target, resolved := service.ResolvedTargetPlatformFromContext(c.Request.Context()); resolved {
		platform = target
	}
	if platform != service.PlatformOpenAI && platform != service.PlatformQwen {
		return false
	}
	enabled, err := h.gatewayService.HasOpenAIVideoAccount(c.Request.Context(), key.GroupID, platform)
	if err != nil {
		h.errorResponse(c, http.StatusServiceUnavailable, "api_error", "Could not check video availability")
		return true
	}
	if !enabled {
		return false
	}
	setActualUpstreamEndpoint(c, "/v1/videos")
	h.handleGrokMedia(c, service.OpenAIVideoEndpointCreate, "")
	return true
}

func (h *OpenAIGatewayHandler) OpenAIVideoLookup(c *gin.Context) {
	key, ok := middleware.GetAPIKeyFromContext(c)
	subject, subjectOK := middleware.GetAuthSubjectFromContext(c)
	id := c.Param("request_id")
	if !ok || !subjectOK || key == nil || h == nil || h.gatewayService == nil || !service.IsOpenAIVideoTaskID(id) {
		h.errorResponse(c, http.StatusNotFound, "not_found_error", "Video request not found")
		return
	}
	pending, err := h.gatewayService.LoadGrokVideoPendingBilling(c.Request.Context(), id, subject.UserID, key.ID)
	if err != nil || pending == nil || (pending.Platform != service.PlatformOpenAI && pending.Platform != service.PlatformQwen) {
		h.errorResponse(c, http.StatusNotFound, "not_found_error", "Video request not found")
		return
	}
	if key.Group == nil || (key.Group.Platform != service.PlatformComposite && key.Group.Platform != pending.Platform) {
		h.errorResponse(c, http.StatusNotFound, "not_found_error", "Video request not found")
		return
	}
	if key.Group.Platform == service.PlatformComposite {
		ensureCompositeTargetPlatform(c, key, firstNonEmptyString(pending.OriginalModel, pending.Model))
		if !compositeTargetPlatformAllowed(c, key, pending.Model, pending.Platform) {
			h.errorResponse(c, http.StatusNotFound, "not_found_error", "Video request not found")
			return
		}
	}
	c.Request = c.Request.WithContext(service.WithResolvedTargetPlatform(c.Request.Context(), pending.Platform))
	endpoint := service.OpenAIVideoEndpointStatus
	if strings.HasSuffix(c.FullPath(), "/content") {
		endpoint = service.OpenAIVideoEndpointContent
	}
	setActualUpstreamEndpoint(c, "/v1/videos")
	h.handleGrokMedia(c, endpoint, id)
}
