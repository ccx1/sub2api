package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestOpsStreamClientRejectionPreservesCurrentTurnUpstreamEvidence(t *testing.T) {
	setupOpsErrorLogTestQueue(t, 1)
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/responses", nil)
	service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalModelConfiguration)
	ops := service.NewOpsService(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	logOpsStreamErrorValue(c, ops, http.StatusOK, service.OpsStreamError{
		ErrType: "api_error", Message: service.InsufficientUserBalanceMessage, IntendedStatus: 404,
		Turn: 2, AccountID: 99, UpstreamStatus: 404, UpstreamModel: "real-upstream-model",
		UpstreamErrors: []*service.OpsUpstreamErrorEvent{{UpstreamStatusCode: 404}},
	})
	entry := (<-opsErrorLogQueue).entry
	require.Equal(t, "provider", entry.ErrorOwner)
	require.Equal(t, "api_error", entry.ErrorType)
	require.Equal(t, "upstream", entry.ErrorPhase)
	require.False(t, entry.IsBusinessLimited)
	require.EqualValues(t, 99, *entry.AccountID)
	require.Equal(t, 404, *entry.UpstreamStatusCode)
	require.NotNil(t, entry.UpstreamErrorsJSON)
	events, err := service.ParseOpsUpstreamErrors(*entry.UpstreamErrorsJSON)
	require.NoError(t, err)
	require.Len(t, events, 1)
}
