package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func registerVideoTaskRoutes(authenticated *gin.RouterGroup, h *handler.VideoTaskHandler, limiter *middleware.PanelRateLimiter, settings *service.SettingService) {
	if h == nil {
		return
	}
	tasks := authenticated.Group("/video-tasks", requireVideoTasksEnabled(settings))
	if limiter != nil {
		tasks.Use(limiter.Heavy())
	}
	tasks.GET("", h.List)
	tasks.GET("/keys", h.Keys)
	tasks.GET("/:id", h.Get)
	tasks.GET("/:id/outputs/:output/content", h.Content)
}

func requireVideoTasksEnabled(settings *service.SettingService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !settings.IsVideoTasksEnabled(c.Request.Context()) {
			c.Header("Cache-Control", "private, no-store")
			response.NotFound(c, "Video task panel is disabled")
			c.Abort()
			return
		}
		c.Next()
	}
}
