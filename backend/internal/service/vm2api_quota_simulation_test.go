package service

import (
	"context"
	"net/http"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// 使用本地 Postman simulation 验证真实 HTTP 客户端，不访问业务实例。
func TestVM2APIResetSimulation(t *testing.T) {
	base := os.Getenv("VM2API_RESET_SIMULATION_URL")
	if base == "" {
		t.Skip("VM2API_RESET_SIMULATION_URL is not configured")
	}
	for _, id := range []string{"ready", "cache-failed", "unknown", "lost", "unavailable"} {
		t.Run(id, func(t *testing.T) {
			vm, account, _ := vm2apiQuotaFixture(t, PlatformOpenAI, func(http.ResponseWriter, *http.Request) { t.Error("unexpected fixture request") })
			repo := vm.repo.(*vm2apiMemoryRepo)
			repo.connection.BaseURL, repo.binding.VMID = base, id
			ctx, cancel, err := OpenAIQuotaResetRequestContext(context.Background(), "simulation-confirmation")
			require.NoError(t, err)
			defer cancel()
			result, err := vm.ResetOpenAIQuota(ctx, account)
			if id == "unknown" || id == "lost" || id == "unavailable" {
				require.ErrorIs(t, err, ErrOpenAIQuotaResetUnconfirmed)
				return
			}
			require.NoError(t, err)
			require.True(t, result.PostResetQuotaKnown)
			require.Equal(t, id == "ready", result.PostResetQuota != nil)
		})
	}
}
