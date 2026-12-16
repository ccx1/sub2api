package admin

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/cyberevidence"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type evidenceHandlerCipher struct{}

func (evidenceHandlerCipher) Encrypt(s string) (string, error) {
	return base64.StdEncoding.EncodeToString([]byte(s)), nil
}
func (evidenceHandlerCipher) Decrypt(s string) (string, error) {
	raw, e := base64.StdEncoding.DecodeString(s)
	return string(raw), e
}

type evidenceHandlerStore struct{ r cyberevidence.Record }

func (s *evidenceHandlerStore) LoadConfig(context.Context) (cyberevidence.Config, error) {
	return cyberevidence.DefaultConfig(), nil
}
func (s *evidenceHandlerStore) SaveConfig(context.Context, cyberevidence.Config) error { return nil }
func (s *evidenceHandlerStore) Save(context.Context, int64, cyberevidence.Prepared, int) error {
	return nil
}
func (s *evidenceHandlerStore) Status(context.Context, int64, string) error { return nil }
func (s *evidenceHandlerStore) Get(_ context.Context, id int64) (cyberevidence.Record, error) {
	if id != s.r.LogID {
		return cyberevidence.Record{}, cyberevidence.ErrNotFound
	}
	return s.r, nil
}
func (s *evidenceHandlerStore) Delete(context.Context, int64) error {
	s.r.Status = "deleted"
	s.r.Ciphertext = ""
	return nil
}
func (s *evidenceHandlerStore) Cleanup(context.Context, int) (int64, error) { return 0, nil }

func evidenceTestRouter(handler *ContentModerationHandler, role string) *gin.Engine {
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if role != "" {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 17})
			c.Set(string(middleware.ContextKeyUserRole), role)
		}
		c.Next()
	})
	router.GET("/logs/:id/evidence", handler.GetCyberEvidence)
	router.GET("/logs/:id/evidence/export", handler.ExportCyberEvidence)
	router.DELETE("/logs/:id/evidence", handler.DeleteCyberEvidence)
	router.GET("/evidence/config", handler.GetCyberEvidenceConfig)
	router.PUT("/evidence/config", handler.UpdateCyberEvidenceConfig)
	return router
}

func evidenceRequest(router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(response, request)
	return response
}

func TestCyberEvidenceRequiresAdminForEveryOperation(t *testing.T) {
	handler := NewContentModerationHandler(nil)
	for _, role := range []string{"", "user", "observer"} {
		router := evidenceTestRouter(handler, role)
		for _, op := range []struct{ method, path string }{
			{"GET", "/logs/7/evidence"}, {"GET", "/logs/7/evidence/export"},
			{"DELETE", "/logs/7/evidence"}, {"GET", "/evidence/config"}, {"PUT", "/evidence/config"},
		} {
			w := evidenceRequest(router, op.method, op.path, "")
			require.Equal(t, http.StatusForbidden, w.Code, "%s %s %s", role, op.method, op.path)
			require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		}
	}
	w := evidenceRequest(evidenceTestRouter(handler, "admin"), "GET", "/logs/7/evidence", "")
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
}

func evidenceFixture(t *testing.T, record cyberevidence.Record) http.Handler {
	t.Helper()
	recorder := cyberevidence.New(&evidenceHandlerStore{r: record}, evidenceHandlerCipher{}, true)
	t.Cleanup(recorder.Close)
	moderation := (&service.ContentModerationService{}).WithCyberEvidence(recorder)
	return evidenceTestRouter(NewContentModerationHandler(moderation), "admin")
}

func TestCyberEvidenceAdminReadExportDelete(t *testing.T) {
	ciphertext, err := (evidenceHandlerCipher{}).Encrypt(`{"input":"synthetic incident","upstream_reason":"synthetic reason"}`)
	require.NoError(t, err)
	router := evidenceFixture(t, cyberevidence.Record{LogID: 7, Status: "saved", Ciphertext: ciphertext})
	for _, path := range []string{"/logs/7/evidence", "/logs/7/evidence/export"} {
		w := evidenceRequest(router, "GET", path, "")
		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		require.Contains(t, w.Body.String(), `"input":"synthetic incident"`)
		require.Contains(t, w.Body.String(), `"upstream_reason":"synthetic reason"`)
		require.NotContains(t, w.Body.String(), ciphertext)
		if strings.HasSuffix(path, "/export") {
			require.Equal(t, `attachment; filename="cyber-evidence-7.json"`, w.Header().Get("Content-Disposition"))
		}
	}
	require.Equal(t, http.StatusOK, evidenceRequest(router, "DELETE", "/logs/7/evidence", "").Code)
	w := evidenceRequest(router, "GET", "/logs/7/evidence", "")
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"status":"deleted"`)
	require.NotContains(t, w.Body.String(), "synthetic incident")
}

func TestCyberEvidenceHistoricalAndErrors(t *testing.T) {
	router := evidenceFixture(t, cyberevidence.Record{LogID: 7, Status: "historical_unavailable"})
	w := evidenceRequest(router, "GET", "/logs/7/evidence", "")
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), "historical_unavailable")
	require.NotContains(t, w.Body.String(), `"payload"`)
	require.Equal(t, http.StatusBadRequest, evidenceRequest(router, "GET", "/logs/0/evidence", "").Code)
	require.Equal(t, http.StatusNotFound, evidenceRequest(router, "GET", "/logs/8/evidence", "").Code)
	broken := evidenceFixture(t, cyberevidence.Record{LogID: 7, Status: "saved", Ciphertext: "@invalid"})
	require.Equal(t, http.StatusServiceUnavailable, evidenceRequest(broken, "GET", "/logs/7/evidence", "").Code)
}

func TestCyberEvidenceAdminConfig(t *testing.T) {
	router := evidenceFixture(t, cyberevidence.Record{})
	for _, body := range []string{`{"enabled":true,"retention_days":31}`, `{"enabled":true,"retention_days":0}`, `{"retention_days":1}`, `{`} {
		require.Equal(t, http.StatusBadRequest, evidenceRequest(router, "PUT", "/evidence/config", body).Code)
	}
	w := evidenceRequest(router, "PUT", "/evidence/config", `{"enabled":false,"retention_days":30}`)
	require.Equal(t, http.StatusOK, w.Code)
	w = evidenceRequest(router, "GET", "/evidence/config", "")
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"enabled":false`)
	require.Contains(t, w.Body.String(), `"retention_days":30`)
	require.Contains(t, w.Body.String(), `"runtime":`)
}
