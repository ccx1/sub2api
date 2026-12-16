package handler

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyAccountPolicyUserCannotChangeOrReadInternalAccounts(t *testing.T) {
	repo := &modelPolicyUserKeyRepository{key: &service.APIKey{ID: 10, UserID: 2, Name: "fixture", AllowedAccountIDs: []int64{7}}}
	svc := service.NewAPIKeyService(repo, &modelPolicyUserRepository{}, nil, nil, nil, nil, &config.Config{})
	h := NewAPIKeyHandler(svc)
	role := service.RoleUser
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
		c.Set(string(middleware.ContextKeyUserRole), role)
		c.Next()
	})
	router.PUT("/api/v1/api-keys/:id", h.Update)
	router.GET("/api/v1/api-keys/:id", h.GetByID)
	for _, body := range []string{`{"name":"renamed","allowed_account_ids":[]}`, `{"name":"renamed","AllowedAccountIDs":[99]}`} {
		request := httptest.NewRequest(http.MethodPut, "/api/v1/api-keys/10", bytes.NewBufferString(body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		require.Equal(t, []int64{7}, repo.key.AllowedAccountIDs)
		require.False(t, repo.fields.AllowedAccountIDs)
		require.NotContains(t, response.Body.String(), "allowed_account_ids")
	}
	for _, admin := range []bool{false, true} {
		if admin {
			role = service.RoleAdmin
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/api-keys/10", nil))
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		require.Equal(t, admin, bytes.Contains(response.Body.Bytes(), []byte(`"allowed_account_ids":[7]`)))
	}
}
