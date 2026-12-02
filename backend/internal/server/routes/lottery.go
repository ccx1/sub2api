package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/gin-gonic/gin"
)

func registerLotteryUserRoutes(group *gin.RouterGroup, h *handler.LotteryHandler) {
	if h == nil {
		return
	}
	routes := group.Group("/lottery")
	routes.GET("", h.Current)
	routes.POST("/draw", h.Draw)
	routes.POST("/chances/purchase", h.PurchaseChances)
	routes.GET("/records", h.Records)
	routes.GET("/winners", h.Winners)
	routes.POST("/fragments/exchange", h.Exchange)
	routes.GET("/fragments/exchanges", h.Exchanges)
}

func registerLotteryAdminRoutes(group *gin.RouterGroup, h *handler.Handlers) {
	if h.Admin == nil || h.Admin.Lottery == nil {
		return
	}
	routes := group.Group("/lottery")
	admin := h.Admin.Lottery
	routes.GET("/config", admin.Config)
	routes.PUT("/config", admin.Save)
	routes.GET("/records", admin.Records)
	routes.POST("/records/:id/fulfill", admin.Fulfill)
	routes.GET("/grants", admin.Grants)
	routes.POST("/grants", admin.Grant)
	routes.GET("/exchanges", admin.Exchanges)
	routes.GET("/purchases", admin.Purchases)
}
