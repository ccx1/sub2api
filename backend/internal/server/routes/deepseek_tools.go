package routes

import (
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func registerDeepseekToolRoutes(group *gin.RouterGroup, gateway *handler.OpenAIGatewayHandler, cfg *config.Config, budget *pkghttputil.BodyMemoryBudget, requireGroup gin.HandlerFunc) {
	tools := group.Group("")
	tools.Use(requireGroup, gateway.AdmitDeepseekUpload, deepseekBodyLimit(cfg, budget))
	tools.Use(func(c *gin.Context) {
		if platform := getGroupPlatform(c); platform != service.PlatformDeepseek && platform != service.PlatformComposite {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": gin.H{"type": "not_found_error", "message": "DeepSeek tools API is not supported for this platform"}})
			return
		}
		c.Next()
	})
	for _, endpoint := range []string{"search", "fetch", "ocr", "asr", "tts"} {
		tools.POST("/tools/"+endpoint, func(c *gin.Context) { gateway.DeepseekTools(c, endpoint) })
	}
	tools.POST("/files", func(c *gin.Context) { gateway.DeepseekTools(c, "files_create") })
	tools.GET("/files", func(c *gin.Context) { gateway.DeepseekTools(c, "files_list") })
	tools.GET("/files/:file_id", func(c *gin.Context) { gateway.DeepseekTools(c, "files_get/"+c.Param("file_id")) })
	tools.GET("/files/:file_id/content", func(c *gin.Context) { gateway.DeepseekTools(c, "files_content/"+c.Param("file_id")) })
	tools.DELETE("/files/:file_id", func(c *gin.Context) { gateway.DeepseekTools(c, "files_delete/"+c.Param("file_id")) })
}

func deepseekBodyLimit(cfg *config.Config, budget *pkghttputil.BodyMemoryBudget) gin.HandlerFunc {
	return func(c *gin.Context) {
		limit := cfg.Gateway.TextMaxBodySize
		path := c.FullPath()
		if path == "/v1/tools/asr" {
			limit = service.DeepseekASRFileLimit + service.DeepseekMultipartOverhead
		} else if path == "/v1/tools/ocr" || (path == "/v1/files" && c.Request.Method == http.MethodPost) {
			limit = service.DeepseekDocumentFileLimit + service.DeepseekMultipartOverhead
		}
		if limit <= 0 {
			limit = cfg.Gateway.MaxBodySize
		}
		if !strings.HasPrefix(path, "/v1/files") && path != "/v1/tools/ocr" && path != "/v1/tools/asr" && cfg.Gateway.MaxBodySize > 0 && cfg.Gateway.MaxBodySize < limit {
			limit = cfg.Gateway.MaxBodySize
		}
		middleware.RequestBodyLimit(limit, budget)(c)
	}
}
