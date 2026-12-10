//go:build unit

package routes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	adminhandler "github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestBEpusdtRoutesRequireIdentityAndRejectScopedPaymentKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	redisServer := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	settings := service.NewSettingService(&scopedPaymentRateSettings{}, nil)
	settings.SetScopedAdminKeyRepository(&scopedRouteKeys{})
	key, _, err := settings.CreateScopedAdminKey(context.Background(), service.ScopedAdminKeyInput{
		Name: "支付只读", Enabled: true, Policy: adminaccess.Policy{GlobalPermissions: []string{"payment.read"}},
	}, 9)
	require.NoError(t, err)
	auth := middleware.NewAdminAuthMiddleware(nil, service.NewUserService(&scopedRouteUsers{}, nil, nil, nil), settings, nil)
	r := gin.New()
	RegisterPaymentRoutes(r.Group("/api/v1"), &handler.PaymentHandler{}, &handler.PaymentWebhookHandler{}, &adminhandler.PaymentHandler{},
		middleware.JWTAuthMiddleware(func(c *gin.Context) { c.AbortWithStatus(http.StatusUnauthorized) }), auth,
		middleware.AuditLogMiddleware(func(c *gin.Context) { c.Next() }), settings, middleware.NewPanelRateLimiter(client, settings), client)
	paths := []struct{ method, path string }{
		{"GET", ""}, {"POST", "/nodes/check"}, {"PUT", "/settings"}, {"POST", "/wallets"},
		{"PUT", "/wallets/1"}, {"DELETE", "/wallets/1"}, {"POST", "/rates/sync"}, {"POST", "/rates"}, {"PUT", "/rate-policy"},
	}
	for _, route := range paths {
		for _, credential := range []string{"", key} {
			req := httptest.NewRequest(route.method, "/api/v1/admin/payment/bepusdt"+route.path, nil)
			if credential != "" {
				req.Header.Set("x-api-key", credential)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, w.Code, "%s %s: %s", route.method, route.path, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/payment/crypto/order", nil))
	require.Equal(t, http.StatusUnauthorized, w.Code)
}
