//go:build unit

package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestLogOpsStreamErrorContextWindowKeepsWireStatusOutsideSLA(t *testing.T) {
	setupOpsErrorLogTestQueue(t, 4)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	setOpsRequestContext(c, "fixture", true)
	service.MarkOpsStreamErrorValue(c, service.OpsStreamError{
		ErrType: "invalid_request_error", Code: "context_length_exceeded", Message: "Input exceeds the model context window.",
		IntendedStatus: http.StatusBadRequest, UpstreamStatus: http.StatusOK, RequestScoped: true,
	})
	logOpsStreamError(c, service.NewOpsService(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil), http.StatusOK)
	require.Equal(t, int64(1), OpsErrorLogQueueLength())
	entry := (<-opsErrorLogQueue).entry
	require.Equal(t, "client", entry.ErrorOwner)
	require.Equal(t, "request", entry.ErrorPhase)
	require.True(t, entry.IsBusinessLimited)
	require.Equal(t, http.StatusBadRequest, entry.StatusCode)
	require.NotNil(t, entry.UpstreamStatusCode)
	require.Equal(t, http.StatusOK, *entry.UpstreamStatusCode)
}
