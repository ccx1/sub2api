//go:build unit

package handler

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestModelCapacityExhaustedResponseAndRetryAfter(t *testing.T) {
	reset := time.Now().Add(90 * time.Second)
	diag := &fakeDiagnoser{resp: service.ModelAvailabilityDiagnosis{Complete: true, HasAccountsInPool: true, HasModelSupport: true, ConfiguredAccounts: 5, ModelSupportedAccounts: 2, ModelRateLimitedAccounts: 2, EarliestRateLimitResetAt: &reset}}
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	cls := classifyNoAccountErrorFromGin(c, diag, &service.APIKey{GroupID: ptrInt64(24)}, "gpt-6.1-sol", "public-sol", service.PlatformOpenAI)
	cls = classifySelectionFailureError(fmt.Errorf("pool=3, filtered: model_rate_limited=1"), cls)
	require.Equal(t, http.StatusServiceUnavailable, cls.Status)
	require.Equal(t, "model_capacity_exhausted", cls.Code)
	require.Equal(t, "90", recorder.Header().Get("Retry-After"))
	require.Contains(t, cls.Message, "public-sol")
	require.NotContains(t, cls.Message, "gpt-6.1-sol")
	(&OpenAIGatewayHandler{}).handleStreamingAwareErrorWithCode(c, cls.Status, cls.ErrType, cls.Code, cls.Message, false, false)
	require.Contains(t, recorder.Body.String(), `"code":"model_capacity_exhausted"`)
}

func TestModelCapacityConservativeFallbacksAndCommittedStream(t *testing.T) {
	reset := time.Now().Add(time.Minute)
	for _, complete := range []bool{false, true} {
		for _, limited := range []int{1, 2} {
			diag := &fakeDiagnoser{resp: service.ModelAvailabilityDiagnosis{Complete: complete, HasAccountsInPool: true, HasModelSupport: true, ModelSupportedAccounts: 2, ModelRateLimitedAccounts: limited, EarliestRateLimitResetAt: &reset}}
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			c.Writer.WriteHeaderNow()
			cls := classifyNoAccountErrorFromGin(c, diag, &service.APIKey{GroupID: ptrInt64(24)}, "sol", "sol", service.PlatformOpenAI)
			require.Empty(t, recorder.Header().Get("Retry-After"))
			if complete && limited == 2 {
				require.Equal(t, "model_capacity_exhausted", cls.Code)
				(&OpenAIGatewayHandler{}).handleStreamingAwareErrorWithCode(c, cls.Status, cls.ErrType, cls.Code, cls.Message, true, false)
				require.Contains(t, recorder.Body.String(), "response.failed")
			} else {
				require.Empty(t, cls.Code)
			}
		}
	}
}

func TestLegacyModelCapacityRetryAfterRemainsCapped(t *testing.T) {
	reset := time.Now().Add(2 * time.Hour)
	diag := &fakeDiagnoser{resp: service.ModelAvailabilityDiagnosis{Complete: true, HasAccountsInPool: true,
		HasModelSupport: true, ModelSupportedAccounts: 1, ModelRateLimitedAccounts: 1, EarliestRateLimitResetAt: &reset}}
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	cls := classifyNoAccountErrorFromGin(c, diag, &service.APIKey{GroupID: ptrInt64(24)}, "model", "model", service.PlatformOpenAI)
	require.Equal(t, "model_capacity_exhausted", cls.Code)
	require.Equal(t, "300", recorder.Header().Get("Retry-After"))
}
