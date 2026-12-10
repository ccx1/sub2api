//go:build unit

package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type streamMonitorContractRepo struct {
	service.ChannelMonitorRepository
	stored *service.ChannelMonitor
}

func (r *streamMonitorContractRepo) Create(_ context.Context, m *service.ChannelMonitor) error {
	m.ID = 42
	copy := *m
	r.stored = &copy
	return nil
}

func (r *streamMonitorContractRepo) GetByID(context.Context, int64) (*service.ChannelMonitor, error) {
	copy := *r.stored
	return &copy, nil
}

func (r *streamMonitorContractRepo) Update(_ context.Context, m *service.ChannelMonitor) error {
	copy := *m
	r.stored = &copy
	return nil
}

func TestChannelMonitorStreamHTTPContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &streamMonitorContractRepo{}
	h := NewChannelMonitorHandler(service.NewChannelMonitorService(repo, duplicateChannelMonitorHandlerEncryptor{}))
	r := gin.New()
	r.POST("/monitors", h.Create)
	r.PUT("/monitors/:id", h.Update)
	r.GET("/monitors/:id", h.Get)
	w := serveMonitorStreamRequest(r, http.MethodPost, "/monitors", `{"name":"legacy","provider":"openai","endpoint":"https://8.8.8.8","api_key":"fixture-secret","primary_model":"fixture-model","interval_seconds":60}`)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	require.False(t, repo.stored.Stream)
	require.Contains(t, w.Body.String(), `"stream":false`)
	for _, enabled := range []bool{false, true} {
		body := fmt.Sprintf(`{"name":"fixture","provider":"openai","endpoint":"https://8.8.8.8","api_key":"fixture-secret","primary_model":"fixture-model","interval_seconds":60,"stream":%t}`, enabled)
		w := serveMonitorStreamRequest(r, http.MethodPost, "/monitors", body)
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		require.Equal(t, enabled, repo.stored.Stream)
		require.NotContains(t, w.Body.String(), "fixture-secret")
		for _, update := range []string{`{"name":"updated"}`, fmt.Sprintf(`{"stream":%t}`, !enabled)} {
			w = serveMonitorStreamRequest(r, http.MethodPut, "/monitors/42", update)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			want := enabled
			if strings.Contains(update, "stream") {
				want = !enabled
			}
			w = serveMonitorStreamRequest(r, http.MethodGet, "/monitors/42", "")
			var response struct {
				Data struct {
					Stream bool `json:"stream"`
				} `json:"data"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
			require.Equal(t, want, response.Data.Stream)
		}
	}
	w = serveMonitorStreamRequest(r, http.MethodPut, "/monitors/42", `{"stream":"true"}`)
	require.Equal(t, http.StatusBadRequest, w.Code)
}

func serveMonitorStreamRequest(r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}
