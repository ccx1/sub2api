package handler

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type keyGroupHandlerGroups struct{ service.GroupRepository }

func (keyGroupHandlerGroups) GetByID(_ context.Context, id int64) (*service.Group, error) {
	if id < 1 || id > 3 {
		return nil, service.ErrGroupNotFound
	}
	return &service.Group{ID: id, Status: service.StatusActive}, nil
}

type keyGroupHandlerPolicy bool

func (p keyGroupHandlerPolicy) APIKeyMultiGroupEnabled(context.Context) (bool, error) {
	return bool(p), nil
}

func keyGroupHandlerRouter() (*gin.Engine, *modelPolicyUserKeyRepository, *service.APIKeyService) {
	gin.SetMode(gin.TestMode)
	repo := &modelPolicyUserKeyRepository{}
	svc := service.NewAPIKeyService(repo, &modelPolicyUserRepository{}, keyGroupHandlerGroups{}, nil, nil, nil, &config.Config{})
	svc.SetGroupPolicy(keyGroupHandlerPolicy(true))
	h := NewAPIKeyHandler(svc)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: 2})
		c.Next()
	})
	router.POST("/api/v1/api-keys", h.Create)
	router.PUT("/api/v1/api-keys/:id", h.Update)
	return router, repo, svc
}

func keyGroupHandlerRequest(router *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	return w
}

func TestAPIKeyGroupManagementHTTPRoundtripAndLegacyEdit(t *testing.T) {
	router, repo, svc := keyGroupHandlerRouter()
	created := keyGroupHandlerRequest(router, http.MethodPost, "/api/v1/api-keys", `{"name":"multi","group_id":1,"group_ids":[1,2,3]}`)
	require.Equal(t, http.StatusOK, created.Code, created.Body.String())
	require.Contains(t, created.Body.String(), `"group_ids":[1,2,3]`)
	require.Equal(t, []int64{1, 2, 3}, repo.key.ConfiguredGroupIDs())
	svc.SetGroupPolicy(keyGroupHandlerPolicy(false))
	updated := keyGroupHandlerRequest(router, http.MethodPut, "/api/v1/api-keys/10", `{"name":"legacy","group_id":1}`)
	require.Equal(t, http.StatusOK, updated.Code, updated.Body.String())
	require.Equal(t, service.APIKeyUpdateFields{Name: true}, repo.fields)
	require.Contains(t, updated.Body.String(), `"group_ids":[1,2,3]`)
	updated = keyGroupHandlerRequest(router, http.MethodPut, "/api/v1/api-keys/10", `{"name":"null is unchanged","group_ids":null}`)
	require.Equal(t, http.StatusOK, updated.Code, updated.Body.String())
	require.Equal(t, service.APIKeyUpdateFields{Name: true}, repo.fields)
	require.Contains(t, updated.Body.String(), `"group_ids":[1,2,3]`)
	updated = keyGroupHandlerRequest(router, http.MethodPut, "/api/v1/api-keys/10", `{"group_ids":[2,1]}`)
	require.Equal(t, http.StatusOK, updated.Code, updated.Body.String())
	require.Equal(t, int64(2), *repo.key.GroupID)
	require.Equal(t, service.APIKeyUpdateFields{GroupID: true, GroupIDs: true, GroupIDsNoExpansion: true}, repo.fields)
	updated = keyGroupHandlerRequest(router, http.MethodPut, "/api/v1/api-keys/10", `{"group_ids":[]}`)
	require.Equal(t, http.StatusOK, updated.Code, updated.Body.String())
	require.Contains(t, updated.Body.String(), `"group_ids":[]`)
	require.Nil(t, repo.key.GroupID)
}

func TestAPIKeyGroupManagementHTTPDisabledExpansionIsRejected(t *testing.T) {
	router, repo, svc := keyGroupHandlerRouter()
	w := keyGroupHandlerRequest(router, http.MethodPost, "/api/v1/api-keys", `{"name":"multi","group_ids":[1,2]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	svc.SetGroupPolicy(keyGroupHandlerPolicy(false))
	w = keyGroupHandlerRequest(router, http.MethodPut, "/api/v1/api-keys/10", `{"group_ids":[1,2,3]}`)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "API_KEY_MULTI_GROUP_DISABLED")
	require.Equal(t, []int64{1, 2}, repo.key.ConfiguredGroupIDs())
}

func TestAPIKeyGroupManagementHTTPValidationBeforeWrite(t *testing.T) {
	for _, body := range []string{
		`{"name":"bad","group_id":1,"group_ids":[2,1]}`,
		`{"name":"bad","group_id":1,"group_ids":[]}`,
		`{"name":"bad","group_ids":[1,1]}`,
		`{"name":"bad","group_ids":[1,0]}`,
		`{"name":"bad","group_ids":[1,2.5]}`,
	} {
		router, repo, _ := keyGroupHandlerRouter()
		response := keyGroupHandlerRequest(router, http.MethodPost, "/api/v1/api-keys", body)
		require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
		require.Nil(t, repo.key)
	}
}
