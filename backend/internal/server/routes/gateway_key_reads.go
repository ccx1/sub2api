package routes

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// 只读元数据在分组模型/生成策略之前注册，仍经过同一Key权威鉴权与归属检查。
func registerGatewayKeyReadRoutes(gateway *gin.RouterGroup, h *handler.Handlers, settings *service.SettingService) {
	gateway.GET("/sub2api/group-health", channelMonitorModeV3Guard(settings), func(c *gin.Context) {
		if h.ChannelMonitorV3 == nil {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}
		h.ChannelMonitorV3.KeyGroupHealth(c)
	})
	gateway.GET("/usage/records", func(c *gin.Context) {
		if h.UsageRecords == nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": gin.H{"type": "api_error", "message": "Usage records unavailable"}})
			return
		}
		h.UsageRecords.List(c)
	})
}
