package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestExcelOnlyRouteRejectsNativeModelBeforeEgress(t *testing.T) {
	account := excelAccount()
	account.Extra["openai_excel_bps_models"] = []string{"gpt-6-astra"}
	upstream := &httpUpstreamRecorder{}
	svc := openAIClientToolsTestService(upstream)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	_, err := svc.Forward(context.Background(), c, account, []byte(`{"model":"gpt-6-sol","input":"native model"}`))
	require.ErrorIs(t, err, errExcelOAuthRouteUnavailable)
	require.Empty(t, upstream.requests)
	account.Credentials["client_id"] = openai.ClientID
	require.NoError(t, svc.validateExcelOAuthRoute(context.Background(), account, "gpt-6-sol"))
}

func TestCodexPrimaryBPSCannotBorrowPrimaryToken(t *testing.T) {
	account := excelAccount()
	account.Credentials["client_id"] = openai.ClientID
	svc := openAIClientToolsTestService(&httpUpstreamRecorder{})
	_, err := svc.getExcelBPSAccessToken(context.Background(), account)
	require.Error(t, err)
	require.Equal(t, "test-token", account.GetCredential("access_token"))
}
