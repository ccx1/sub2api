package routes

import (
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestLotteryRouteContractRequiresTheInheritedIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	root := router.Group("/api/v1")
	registerLotteryUserRoutes(root, &handler.LotteryHandler{})
	h := &handler.Handlers{Admin: &handler.AdminHandlers{Lottery: &admin.LotteryHandler{}}}
	registerLotteryAdminRoutes(root.Group("/admin"), h)
	routes := []struct{ method, path string }{
		{"GET", "/lottery"}, {"POST", "/lottery/draw"}, {"GET", "/lottery/records"},
		{"POST", "/lottery/chances/purchase"},
		{"GET", "/lottery/winners"}, {"POST", "/lottery/fragments/exchange"}, {"GET", "/lottery/fragments/exchanges"},
		{"GET", "/admin/lottery/config"}, {"PUT", "/admin/lottery/config"}, {"GET", "/admin/lottery/records"},
		{"POST", "/admin/lottery/records/1/fulfill"}, {"GET", "/admin/lottery/grants"},
		{"POST", "/admin/lottery/grants"}, {"GET", "/admin/lottery/exchanges"},
		{"GET", "/admin/lottery/purchases"},
	}
	for _, route := range routes {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(route.method, "/api/v1"+route.path, nil))
		require.Equal(t, 401, recorder.Code, route.method+" "+route.path)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest("GET", "/api/v1/lottery/purchases", nil))
	require.Equal(t, 404, recorder.Code)
}
