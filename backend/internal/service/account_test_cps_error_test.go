//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAccountTestCPSStreamErrorsApplyActualModelProtectionOnce(t *testing.T) {
	for _, terminal := range []string{
		`{"type":"error","error":{"code":"rate_limit_exceeded","message":"Spark quota reached"}}`,
		`{"type":"response.failed","response":{"model":"response-alias","error":{"code":"rate_limit_exceeded","message":"Spark quota reached"}}}`,
	} {
		s, u, a, c, w := accountTestCPSFixture(t, "data: "+terminal+"\n\n")
		repo := cpsStreamErrorProtection(t, s.openaiGatewayService)
		u.response.Header = cpsSparkQuotaHeaders()
		u.response.Header.Set("Content-Type", "text/event-stream")
		require.ErrorContains(t, s.testOpenAIAccountConnection(c, a, cpsSparkModel, "", ""), "Spark quota reached")
		assertCPSSparkOnlyBlocked(t, s.openaiGatewayService, a, repo)
		require.Contains(t, w.Body.String(), `"type":"error"`)
		require.NotContains(t, w.Body.String(), `"success":true`)
	}
}

func TestAccountTestCPSNativeQualityStreamErrorHasNoAccountSideEffects(t *testing.T) {
	s, u, a, c, _ := accountTestCPSFixture(t, "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"rate_limit_exceeded\",\"message\":\"quota reached\"}}}\n\n")
	repo := cpsStreamErrorProtection(t, s.openaiGatewayService)
	u.response.Header = cpsSparkQuotaHeaders()
	u.response.Header.Set("Content-Type", "text/event-stream")
	c.Request = c.Request.WithContext(WithNativeQualityProbe(c.Request.Context()))
	require.Error(t, s.testOpenAIAccountConnection(c, a, cpsSparkModel, "", ""))
	require.Zero(t, repo.setModelRateLimitCalls)
	require.Zero(t, repo.setRateLimitedCalls)
	require.False(t, s.openaiGatewayService.isOpenAIAccountRuntimeBlocked(a))
}
