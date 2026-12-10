package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestProviderGroupsReachOpenAIHandlerFamily(t *testing.T) {
	for _, platform := range []string{service.PlatformQwen, service.PlatformMiMo, service.PlatformDoubao,
		service.PlatformHunyuan, service.PlatformCommandCode, service.PlatformMistral, service.PlatformCline} {
		t.Run(platform, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			r := gin.New()
			RegisterGatewayRoutes(r, &handler.Handlers{Gateway: &handler.GatewayHandler{},
				OpenAIGateway: &handler.OpenAIGatewayHandler{}, AsyncImage: handler.NewAsyncImageHandler(nil, nil)},
				middleware.APIKeyAuthMiddleware(func(c *gin.Context) {
					groupID := int64(1)
					c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 1, GroupID: &groupID,
						Group: &service.Group{ID: 1, Platform: platform}})
					c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
					c.Next()
				}), nil, nil, nil, nil, nil, &config.Config{Gateway: config.GatewayConfig{MaxBodySize: 1024, TextMaxBodySize: 1024}})
			for _, path := range []string{"/v1/chat/completions", "/v1/responses", "/v1/messages", "/v1/messages/count_tokens"} {
				// 空对象在通用处理链会成为参数错误；OpenAI 处理链先检查依赖并返回503。
				// 用实际注册路由与处理器证明派发，不用替代handler掩盖错误路由。
				w := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
				req.Header.Set("Content-Type", "application/json")
				r.ServeHTTP(w, req)
				require.Equal(t, http.StatusServiceUnavailable, w.Code, "%s: %s", path, w.Body.String())
				require.Contains(t, w.Body.String(), "Service temporarily unavailable")
			}
		})
	}
}
