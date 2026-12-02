package service

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCPSHostingUsagePassiveAndForceUseSeparateRemoteOperations(t *testing.T) {
	for _, kind := range []string{AccountTypeOAuth, AccountTypeSetupToken} {
		t.Run(kind, func(t *testing.T) {
			vm, account, remote := cpsQuotaFixture(t)
			account.Type = kind
			info, err := vm.accountUsage(t.Context(), account, false)
			require.NoError(t, err)
			require.Equal(t, "cps", info.Source)
			require.Equal(t, 25.0, info.FiveHour.Utilization)
			require.Equal(t, 50.0, info.SevenDay.Utilization)
			require.Nil(t, info.FiveHour.ResetsAt)
			require.Nil(t, info.UpdatedAt, "相对文案不能作为机器采样时间")
			require.Zero(t, remote.calls["POST /api/admin/accounts/quota/refresh"])
			_, err = vm.accountUsage(t.Context(), account, true)
			require.NoError(t, err)
			require.Equal(t, 1, remote.calls["POST /api/admin/accounts/quota/refresh"])
		})
	}
}

func TestCPSHostingUsagePausedAccountRemainsQueryableWithoutResuming(t *testing.T) {
	vm, account, remote := cpsQuotaFixture(t)
	account.Status, account.Schedulable = StatusError, false
	repo := vm.repo.(*vm2apiMemoryRepo)
	repo.binding.DesiredState, repo.binding.ObservedState, remote.enabled = "stopped", "stopped", false
	usage := &AccountUsageService{vm2apiService: vm}
	info, err := usage.GetUsageForAccount(t.Context(), account, true)
	require.NoError(t, err)
	require.Equal(t, "cps", info.Source)
	require.Equal(t, 25.0, info.FiveHour.Utilization)
	require.False(t, account.Schedulable)
	require.Equal(t, StatusError, account.Status)
	require.False(t, remote.enabled)
	for path := range remote.calls {
		require.NotContains(t, path, "update")
	}
}

func TestCPSHostingUsageFailureNeverUsesVMOrLocalCredentials(t *testing.T) {
	vm, account, remote := cpsQuotaFixture(t)
	remote.quotaStatus = http.StatusServiceUnavailable
	usage := &AccountUsageService{vm2apiService: vm, cache: NewUsageCache()}
	_, err := usage.GetUsageForAccount(t.Context(), account, true)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "private-upstream-error")
	for path := range remote.calls {
		require.Contains(t, path, "/api/admin/")
		require.NotContains(t, path, "/vms/")
	}
}
