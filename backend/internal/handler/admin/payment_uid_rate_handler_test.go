//go:build unit

package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type uidRateHandlerSettings struct {
	service.SettingRepository
	values map[string]string
}

func (r *uidRateHandlerSettings) GetValue(_ context.Context, key string) (string, error) {
	return r.values[key], nil
}

func (r *uidRateHandlerSettings) Set(_ context.Context, key, value string) error {
	r.values[key] = value
	return nil
}

func TestUIDRateAdminHTTPContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &uidRateHandlerSettings{values: make(map[string]string)}
	h := NewPaymentHandler(nil, service.NewPaymentConfigService(nil, repo, nil))
	router := gin.New()
	router.GET("/uid-rates", h.GetUIDRates)
	router.PUT("/uid-rates", h.SaveUIDRate)
	router.POST("/uid-rates/sync", h.SyncUIDRates)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(w, r)
		return w
	}
	w := request(http.MethodGet, "/uid-rates", "")
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"effective_rate":""`)
	w = request(http.MethodPut, "/uid-rates", `{"currency":"USD","source":"manual","fixed_rate":"1.01","adjustment":"-9"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), `"saved":true`)
	w = request(http.MethodPost, "/uid-rates/sync", `{"currency":"USD"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), `"effective_rate":"1.01"`)
	for _, body := range []string{`{}`, `{"currency":"USDT"}`, `{"currency":"CNY","source":"manual","fixed_rate":1}`, `{"currency":"CNY","source":"manual","fixed_rate":"NaN"}`} {
		w = request(http.MethodPut, "/uid-rates", body)
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	}
	w = request(http.MethodPost, "/uid-rates/sync", `{"currency":"BAD"}`)
	require.Equal(t, http.StatusBadRequest, w.Code)
}
