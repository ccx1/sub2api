package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPelicanQuestionBankRoutesRequireAdminAndStepUp(t *testing.T) {
	router := gin.New()
	authorized, steppedUp := false, false
	group := router.Group("/api/v1/admin", func(c *gin.Context) {
		if !authorized {
			c.AbortWithStatus(http.StatusUnauthorized)
		}
	})
	registerAccountRoutes(group, &handler.Handlers{Admin: &handler.AdminHandlers{Account: &admin.AccountHandler{}}}, func(c *gin.Context) {
		if !steppedUp {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		c.Next()
	})
	for _, path := range []string{"/pelican-question-bank", "/pelican-question"} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/admin/accounts"+path, nil))
		require.Equal(t, http.StatusUnauthorized, response.Code)
	}
	authorized = true
	request := func() int {
		req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/accounts/pelican-question-bank", strings.NewReader(`{`))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response.Code
	}
	require.Equal(t, http.StatusForbidden, request())
	steppedUp = true
	require.Equal(t, http.StatusBadRequest, request())
}
