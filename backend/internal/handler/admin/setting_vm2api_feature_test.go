package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type vm2apiFeatureHandlerRepo struct {
	service.VM2APIRepository
	enabled bool
	writes  int
	err     error
}

func (r *vm2apiFeatureHandlerRepo) VM2APIEnabled(context.Context) (bool, error) {
	return r.enabled, r.err
}

func (r *vm2apiFeatureHandlerRepo) SetVM2APIEnabled(_ context.Context, enabled bool) error {
	if r.err != nil {
		return r.err
	}
	r.enabled = enabled
	r.writes++
	return nil
}

func serveVM2APIFeature(h *SettingHandler, method, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(method, "/api/v1/admin/settings/vm2api", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	if method == http.MethodGet {
		h.GetVM2APIFeatureSettings(c)
	} else {
		h.UpdateVM2APIFeatureSettings(c)
	}
	return rec
}

func TestVM2APIFeatureSettingsReadSaveAndValidation(t *testing.T) {
	repo := &vm2apiFeatureHandlerRepo{enabled: true}
	settings := service.NewSettingService(nil, &config.Config{})
	settings.SetVM2APIService(service.NewVM2APIService(repo, nil))
	h := &SettingHandler{settingService: settings}
	for _, enabled := range []bool{false, true} {
		body, err := json.Marshal(map[string]bool{"enabled": enabled})
		require.NoError(t, err)
		rec := serveVM2APIFeature(h, http.MethodPut, string(body))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		rec = serveVM2APIFeature(h, http.MethodGet, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var result struct {
			Data struct {
				Enabled bool `json:"enabled"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
		require.Equal(t, enabled, result.Data.Enabled)
	}
	for _, body := range []string{`{}`, `{"enabled":null}`, `{"enabled":"false"}`, `null`} {
		rec := serveVM2APIFeature(h, http.MethodPut, body)
		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	}
	require.Equal(t, 2, repo.writes)
}

func TestVM2APIFeatureSettingsReportsPersistenceFailure(t *testing.T) {
	repo := &vm2apiFeatureHandlerRepo{enabled: true, err: errors.New("settings unavailable")}
	settings := service.NewSettingService(nil, &config.Config{})
	settings.SetVM2APIService(service.NewVM2APIService(repo, nil))
	h := &SettingHandler{settingService: settings}
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		rec := serveVM2APIFeature(h, method, `{"enabled":false}`)
		require.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
	}
	require.True(t, repo.enabled)
	require.Zero(t, repo.writes)
}
