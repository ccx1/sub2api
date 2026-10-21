package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type vm2apiConnectionDeleteStore struct {
	service.VM2APIRepository
	id  string
	err error
}

func (r *vm2apiConnectionDeleteStore) DeleteConnection(_ context.Context, id string) error {
	r.id = id
	return r.err
}

func TestDeleteVM2APIConnectionReturnsTypedErrors(t *testing.T) {
	for _, test := range []struct {
		name, id string
		err      error
		status   int
	}{
		{name: "success", id: "conn", status: http.StatusOK},
		{name: "missing", id: "conn", err: service.ErrVM2APIConnectionNotFound, status: http.StatusNotFound},
		{name: "referenced", id: "conn", err: service.ErrVM2APIConnectionInUse, status: http.StatusConflict},
		{name: "query failure", id: "conn", err: errors.New("database unavailable"), status: http.StatusInternalServerError},
		{name: "empty ID", status: http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := &vm2apiConnectionDeleteStore{err: test.err}
			settings := service.NewSettingService(nil, &config.Config{})
			settings.SetVM2APIService(service.NewVM2APIService(repo, nil))
			h := &SettingHandler{settingService: settings}
			rec := serveVM2APIConnectionDelete(h, test.id)
			require.Equal(t, test.status, rec.Code, rec.Body.String())
			if test.id == "" {
				require.Empty(t, repo.id)
			} else {
				require.Equal(t, test.id, repo.id)
			}
			if test.status == http.StatusOK {
				require.JSONEq(t, `{"code":0,"message":"success","data":{"deleted":true}}`, rec.Body.String())
			}
		})
	}
}

func TestDeleteVM2APIConnectionRejectsUnavailableRuntime(t *testing.T) {
	rec := serveVM2APIConnectionDelete(&SettingHandler{}, "conn")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
}

func serveVM2APIConnectionDelete(h *SettingHandler, id string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.DELETE("/settings/vm2api/connections/:id", h.DeleteVM2APIConnection)
	router.DELETE("/settings/vm2api/connections", h.DeleteVM2APIConnection)
	path := "/settings/vm2api/connections"
	if id != "" {
		path += "/" + id
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, path, nil))
	return rec
}

type vm2apiConnectionSaveStore struct {
	service.VM2APIRepository
	connection *service.VM2APIConnection
}

func (r *vm2apiConnectionSaveStore) GetConnection(context.Context, string) (*service.VM2APIConnection, error) {
	return r.connection, nil
}

func (r *vm2apiConnectionSaveStore) SaveConnection(_ context.Context, input *service.VM2APIConnection) error {
	copy := *input
	r.connection = &copy
	return nil
}

type vm2apiConnectionSaveEncryptor struct{}

func (vm2apiConnectionSaveEncryptor) Encrypt(value string) (string, error) {
	return "cipher:" + value, nil
}

func (vm2apiConnectionSaveEncryptor) Decrypt(value string) (string, error) {
	return value, nil
}

func TestSaveVM2APIConnectionReportsStoredManagementKey(t *testing.T) {
	for _, preserve := range []bool{false, true} {
		t.Run(map[bool]string{false: "new key", true: "preserved key"}[preserve], func(t *testing.T) {
			repo := &vm2apiConnectionSaveStore{}
			input := service.VM2APIConnection{ID: "conn", BaseURL: "https://vm.example", TenantUserID: "tenant", RuntimeType: "docker", ManagementKey: "test-key", Enabled: true}
			if preserve {
				previous := input
				previous.ManagementKey = ""
				previous.ManagementKeyCiphertext = "cipher:previous"
				repo.connection = &previous
				input.ManagementKey = ""
			}
			settings := service.NewSettingService(nil, &config.Config{})
			settings.SetVM2APIService(service.NewVM2APIService(repo, vm2apiConnectionSaveEncryptor{}))
			h := &SettingHandler{settingService: settings}
			gin.SetMode(gin.TestMode)
			router := gin.New()
			router.POST("/settings/vm2api/connections", h.SaveVM2APIConnection)
			body, err := json.Marshal(input)
			require.NoError(t, err)
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/settings/vm2api/connections", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(rec, req)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			var result struct {
				Data service.VM2APIConnection `json:"data"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
			require.True(t, result.Data.ManagementKeySet)
			require.Empty(t, result.Data.ManagementKey)
			require.NotContains(t, rec.Body.String(), "cipher:")
			require.NotContains(t, rec.Body.String(), "test-key")
		})
	}
}
