package service

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCPSHostingQuotaUsesRealManagementContract(t *testing.T) {
	vm, account, remote := cpsQuotaFixture(t)
	accounts := &vm2apiQuotaAccountRepo{accounts: map[int64]*Account{account.ID: account}}
	quota := &OpenAIQuotaService{accountRepo: accounts, vm2apiService: vm}
	usage, err := quota.QueryUsage(t.Context(), account.ID)
	require.NoError(t, err)
	require.Equal(t, "plus", usage.PlanType)
	require.Equal(t, "workspace-id", usage.AccountID)
	require.Equal(t, 25.0, usage.RateLimit.PrimaryWindow.UsedPercent)
	require.Equal(t, 50.0, usage.RateLimit.SecondaryWindow.UsedPercent)
	require.EqualValues(t, 18000, usage.RateLimit.PrimaryWindow.LimitWindowSeconds)
	require.Zero(t, usage.RateLimit.PrimaryWindow.ResetAt, "无时区的展示时间不能充当机器时间")
	require.Equal(t, "0.0123456789012345", *usage.Credits.Balance)
	require.True(t, usage.Credits.HasCredits)
	require.Equal(t, 2, usage.RateLimitResetCredits.AvailableCount)
	require.Equal(t, 1, remote.calls["POST /api/admin/accounts/quota/refresh"])
	require.Equal(t, 1, remote.calls["GET /api/admin/accounts/reset-credits"])
}

func TestCPSHostingQuotaRejectsRemoteFailureOrChangedIdentity(t *testing.T) {
	for _, scenario := range []string{"unavailable", "wrong_id", "wrong_provider", "mixed_group", "binding_change", "disabled_connection", "unsupported"} {
		t.Run(scenario, func(t *testing.T) {
			vm, account, remote := cpsQuotaFixture(t)
			repo := vm.repo.(*vm2apiMemoryRepo)
			switch scenario {
			case "unavailable":
				remote.quotaStatus = http.StatusBadGateway
			case "wrong_id":
				remote.wrongID = true
			case "wrong_provider":
				remote.wrongProvider = true
			case "mixed_group":
				remote.members = 2
			case "binding_change":
				remote.onQuota = func() { repo.binding.Generation++ }
			case "disabled_connection":
				repo.connection.Enabled = false
			case "unsupported":
				remote.unsupported = true
			}
			usage, err := vm.QueryOpenAIQuota(t.Context(), account)
			require.Error(t, err)
			require.Nil(t, usage)
			require.NotContains(t, err.Error(), "private-upstream-error")
			require.NotContains(t, err.Error(), "cps-management-fixture")
			if scenario == "mixed_group" || scenario == "disabled_connection" || scenario == "unsupported" {
				require.Zero(t, remote.calls["POST /api/admin/accounts/quota/refresh"])
			}
		})
	}
}

func TestCPSHostingQuotaWindowClassificationIgnoresSparkAndUnknownDurations(t *testing.T) {
	vm, account, remote := cpsQuotaFixture(t)
	remote.quota["limitReached"] = true
	remote.quota["windows"] = []any{
		map[string]any{"limitId": "spark", "windowSeconds": 18000, "usedPercent": 100.0, "limitReached": true},
		map[string]any{"limitId": "codex", "windowSeconds": 604800, "usedPercent": 0.0, "role": "primary"},
		map[string]any{"limitId": "codex", "windowSeconds": 3600, "usedPercent": 90.0, "role": "secondary"},
	}
	usage, err := vm.QueryOpenAIQuota(t.Context(), account)
	require.NoError(t, err)
	require.Nil(t, usage.RateLimit.PrimaryWindow)
	require.Zero(t, usage.RateLimit.SecondaryWindow.UsedPercent)
	require.True(t, usage.RateLimit.Allowed, "Spark 独立桶触顶不能冒充账号全局额度触顶")
	remote.quota["windows"] = []any{map[string]any{"limitId": "codex", "windowSeconds": 18000, "usedPercent": -1}}
	_, err = vm.QueryOpenAIQuota(t.Context(), account)
	require.Error(t, err)
}

func TestCPSHostingQuotaVMClientAndClaudeOperationsFailClosed(t *testing.T) {
	vm, account, remote := cpsQuotaFixture(t)
	_, _, err := vm.quotaAccountClient(t.Context(), account, PlatformOpenAI, false)
	require.Error(t, err)
	require.Empty(t, remote.calls)
	_, err = vm.QueryClaudeResetCredits(t.Context(), account)
	require.Error(t, err)
	_, err = vm.RedeemClaudeResetCredit(t.Context(), account, "one-operation")
	require.Error(t, err)
	require.Empty(t, remote.calls)
}

func TestCPSHostingResetKeepsStableUUIDv4AndConfirmedOutcome(t *testing.T) {
	vm, account, remote := cpsQuotaFixture(t)
	ctx, cancel, err := OpenAIQuotaResetRequestContext(context.Background(), "one-confirmation")
	require.NoError(t, err)
	defer cancel()
	for range 2 {
		result, err := vm.ResetOpenAIQuota(ctx, account)
		require.NoError(t, err)
		require.Equal(t, "reset", result.Code)
		require.Equal(t, "credit-id", result.Credit.ID)
		require.Zero(t, result.WindowsReset, "CPS 未返回重置窗口数，不制造次数")
		require.True(t, result.PostResetQuotaKnown)
		require.NotNil(t, result.PostResetQuota)
	}
	require.Len(t, remote.resetIDs, 2)
	require.Equal(t, remote.resetIDs[0], remote.resetIDs[1])
	remote.quotaStatus = http.StatusBadGateway
	result, err := vm.ResetOpenAIQuota(ctx, account)
	require.NoError(t, err, "消费已成功，回读失败不诱导重复消费")
	require.True(t, result.PostResetQuotaKnown)
	require.Nil(t, result.PostResetQuota)
}

func TestCPSHostingResetUncertainAndRejectedOutcomes(t *testing.T) {
	for _, status := range []int{http.StatusBadGateway, http.StatusBadRequest} {
		vm, account, remote := cpsQuotaFixture(t)
		remote.resetStatus = status
		_, err := vm.ResetOpenAIQuota(t.Context(), account)
		require.Error(t, err)
		if status >= 500 {
			require.ErrorIs(t, err, ErrOpenAIQuotaResetUnconfirmed)
		} else {
			require.NotErrorIs(t, err, ErrOpenAIQuotaResetUnconfirmed)
		}
		require.Equal(t, 1, remote.calls["POST /api/admin/accounts/reset-credits"])
	}
}
