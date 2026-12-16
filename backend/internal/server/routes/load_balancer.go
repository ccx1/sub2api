package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

func registerLoadBalancerRoutes(admin *gin.RouterGroup, h *handler.Handlers, stepUp middleware.StepUpAuthMiddleware) {
	if h.Admin.System == nil {
		return
	}
	lb := admin.Group("/system/load-balancer")
	lb.GET("", h.Admin.System.LoadBalancerState)
	lb.GET("/releases", h.Admin.System.LoadBalancerReleases)
	lb.POST("/refresh", h.Admin.System.LoadBalancerRefresh)
	lb.POST("/tasks", gin.HandlerFunc(stepUp), h.Admin.System.LoadBalancerAction)
	lb.POST("/tasks/:id/cancel", gin.HandlerFunc(stepUp), h.Admin.System.LoadBalancerCancel)
	lb.POST("/tasks/:id/reconcile", gin.HandlerFunc(stepUp), h.Admin.System.LoadBalancerReconcile)
}
