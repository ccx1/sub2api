package routes

import (
	"io"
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

var deepseekRouteCases = []struct{ method, path string }{
	{"POST", "/v1/tools/search"}, {"POST", "/v1/tools/fetch"}, {"POST", "/v1/tools/ocr"},
	{"POST", "/v1/tools/asr"}, {"POST", "/v1/tools/tts"}, {"POST", "/v1/files"},
	{"GET", "/v1/files"}, {"GET", "/v1/files/file-1"}, {"GET", "/v1/files/file-1/content"}, {"DELETE", "/v1/files/file-1"},
}

type deepseekCountingBody struct{ reads int }

func (b *deepseekCountingBody) Read([]byte) (int, error) { b.reads++; return 0, io.EOF }
func (*deepseekCountingBody) Close() error               { return nil }

func TestDeepseekRoutesRequireAuthenticationBeforeBodyRead(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterGatewayRoutes(r, &handler.Handlers{Gateway: &handler.GatewayHandler{}, OpenAIGateway: &handler.OpenAIGatewayHandler{},
		AsyncImage: handler.NewAsyncImageHandler(nil, nil)},
		middleware.APIKeyAuthMiddleware(func(c *gin.Context) { c.AbortWithStatus(http.StatusUnauthorized) }),
		nil, nil, nil, nil, nil, &config.Config{})
	for _, route := range deepseekRouteCases {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			body := &deepseekCountingBody{}
			req := httptest.NewRequest(route.method, route.path, nil)
			req.Body = body
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, http.StatusUnauthorized, w.Code)
			require.Zero(t, body.reads)
		})
	}
}

func TestDeepseekRoutesRejectOtherPlatformsBeforeBodyRead(t *testing.T) {
	r := newGatewayRoutesTestRouterWithGroup(&service.Group{Platform: service.PlatformOpenAI})
	for _, route := range deepseekRouteCases {
		body := &deepseekCountingBody{}
		req := httptest.NewRequest(route.method, route.path, nil)
		req.Body = body
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusNotFound, w.Code, route.path)
		require.Zero(t, body.reads, route.path)
	}
}

func TestDeepseekBodyLimitsPreserveDedicatedUploadAllowance(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{Gateway: config.GatewayConfig{MaxBodySize: 8, TextMaxBodySize: 8}}
	r := gin.New()
	group := r.Group("/v1", deepseekBodyLimit(cfg, nil))
	read := func(c *gin.Context) {
		_, err := io.Copy(io.Discard, c.Request.Body)
		if err != nil {
			c.Status(http.StatusRequestEntityTooLarge)
		} else {
			c.Status(http.StatusNoContent)
		}
	}
	for _, path := range []string{"/tools/search", "/tools/tts", "/tools/asr", "/tools/ocr", "/files"} {
		group.POST(path, read)
	}
	for _, tc := range []struct {
		path   string
		status int
	}{
		{"/v1/tools/search", 413}, {"/v1/tools/tts", 413}, {"/v1/tools/asr", 204}, {"/v1/tools/ocr", 204}, {"/v1/files", 204},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("POST", tc.path, strings.NewReader("123456789")))
		require.Equal(t, tc.status, w.Code, tc.path)
	}
}
