package middleware

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestCyberEvidenceAdminActionsNeverRetainBody(t *testing.T) {
	repository := &auditCaptureRepository{}
	audit := service.NewAuditLogService(repository, nil)
	audit.Start()
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(string(ContextKeyUser), AuthSubject{UserID: 77})
		c.Set(string(ContextKeyUserRole), service.RoleAdmin)
	})
	router.Use(gin.HandlerFunc(NewAuditLogMiddleware(audit)))
	requests := []struct{ method, route, path, action string }{
		{http.MethodGet, "/logs/:id/evidence", "/logs/7/evidence", "admin.cyber_evidence.read"},
		{http.MethodGet, "/logs/:id/evidence/export", "/logs/7/evidence/export", "admin.cyber_evidence.export"},
		{http.MethodDelete, "/logs/:id/evidence", "/logs/7/evidence", "admin.cyber_evidence.delete"},
		{http.MethodPut, "/evidence/config", "/evidence/config", "admin.cyber_evidence.config.update"},
	}
	const prefix = "/api/v1/admin/risk-control"
	for _, request := range requests {
		router.Handle(request.method, prefix+request.route, func(c *gin.Context) {
			SetAuditExtra(c, map[string]any{"event_id": 7, "enabled": true, "input": "private-input-canary"})
			c.JSON(http.StatusOK, gin.H{"input": "private-input-canary"})
		})
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(request.method, prefix+request.path, bytes.NewBufferString(`{"input":"private-input-canary"}`))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, req)
		require.Equal(t, http.StatusOK, recorder.Code)
	}
	audit.Stop()
	repository.mu.Lock()
	defer repository.mu.Unlock()
	require.Len(t, repository.logs, len(requests))
	seen := map[string]bool{}
	for _, entry := range repository.logs {
		seen[entry.Action] = true
		require.NotContains(t, entry.RequestBody, "private-input-canary")
		require.NotContains(t, entry.Extra, "input")
		require.EqualValues(t, 7, entry.Extra["event_id"])
	}
	for _, request := range requests {
		require.True(t, seen[request.action], request.action)
	}
}
