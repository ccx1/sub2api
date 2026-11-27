package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/gin-gonic/gin"
)

// Worker 自带单用途密钥鉴权，各回调还验证租约和配置版本。
func RegisterExcelOAuthWorkerRoutes(v1 *gin.RouterGroup, h *handler.Handlers) {
	if h.Admin == nil || h.Admin.OpenAIExcelOAuth == nil {
		return
	}
	// 统一 Worker 已接管该协议（含 Excel profile）；旧处理器仅用于未启用统一服务的兼容模式。
	if h.Admin.OpenAIOAuthReauth != nil {
		return
	}
	worker := v1.Group("/internal/openai-reauth")
	worker.POST("/runtime-settings", h.Admin.OpenAIExcelOAuth.WorkerRuntime)
	worker.POST("/claim", h.Admin.OpenAIExcelOAuth.WorkerClaim)
	worker.POST("/:id/progress", h.Admin.OpenAIExcelOAuth.WorkerProgress)
	worker.POST("/:id/credentials", h.Admin.OpenAIExcelOAuth.WorkerCredentials)
	worker.POST("/:id/fail", h.Admin.OpenAIExcelOAuth.WorkerFail)
}
