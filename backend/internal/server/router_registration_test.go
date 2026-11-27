//go:build unit

package server_test

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func populateRouteHandlers(value reflect.Value) {
	for i := 0; i < value.NumField(); i++ {
		field := value.Field(i)
		if field.CanSet() && field.Kind() == reflect.Pointer && field.Type().Elem().Kind() == reflect.Struct {
			field.Set(reflect.New(field.Type().Elem()))
		}
	}
}

func TestSetupRouterRegistersAllHandlersWithoutPanic(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &handler.Handlers{}
	populateRouteHandlers(reflect.ValueOf(h).Elem())
	populateRouteHandlers(reflect.ValueOf(h.Admin).Elem())
	cfg := &config.Config{RunMode: config.RunModeStandard}
	settings := service.NewSettingService(newStubSettingRepo(), cfg)
	noAuth := func(c *gin.Context) { c.Next() }
	router := gin.New()
	require.NotPanics(t, func() {
		server.SetupRouter(router, h, noAuth, noAuth, noAuth, noAuth, noAuth, noAuth,
			nil, nil, nil, settings, nil, cfg, nil)
	})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/health", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.JSONEq(t, `{"status":"ok"}`, recorder.Body.String())
	registered := map[string]bool{}
	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = true
	}
	for _, path := range []string{
		"POST /api/v1/internal/openai-reauth/runtime-settings",
		"POST /api/v1/internal/openai-reauth/claim",
		"POST /api/v1/internal/openai-reauth/:task_id/callback",
		"POST /api/v1/internal/openai-reauth/session-export/claim",
		"GET /api/v1/admin/accounts/:id/excel-oauth",
	} {
		require.True(t, registered[path], path)
	}
}
