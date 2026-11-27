//go:build unit

package admin

import (
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestOpenAIResetQuotaVMPostSnapshotAvoidsSecondQuery(t *testing.T) {
	for _, snapshot := range []bool{true, false} {
		quota := successfulOpenAIQuotaWorkflowStub()
		quota.resetResult.PostResetQuotaKnown = true
		if snapshot {
			quota.resetResult.PostResetQuota = quota.queryResult
		}
		h := &OpenAIOAuthHandler{adminService: recoveredAccountStub(), quotaService: quota, rateLimitService: &openAIAccountStateRecovererStub{}}
		status, reply := performOpenAIQuotaResetRequest(t, h)
		require.Equal(t, http.StatusOK, status)
		require.Zero(t, quota.queryCalls)
		require.Equal(t, snapshot, reply.Data.CacheRefreshed)
		if !snapshot {
			require.Equal(t, service.OpenAIQuotaResetWarningCacheRefreshFailed, reply.Data.WarningCode)
		}
	}
}
