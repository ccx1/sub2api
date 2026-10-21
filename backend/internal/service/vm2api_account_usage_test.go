package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestVM2APIUsageUsesRemoteWindowsAndProbe(t *testing.T) {
	for _, platform := range []string{PlatformOpenAI, PlatformAnthropic} {
		t.Run(platform, func(t *testing.T) {
			vm, account, calls := vm2apiUsageFixture(t, platform, http.StatusOK)
			repo := &stubOpenAIAccountRepo{accounts: []Account{*account}}
			usage := &AccountUsageService{accountRepo: repo, cache: NewUsageCache(), vm2apiService: vm}
			info, err := usage.GetUsage(context.Background(), account.ID)
			require.NoError(t, err)
			require.Equal(t, "vm2api", info.Source)
			require.Equal(t, 25.0, info.FiveHour.Utilization)
			require.Equal(t, 50.0, info.SevenDay.Utilization)
			require.Positive(t, info.FiveHour.RemainingSeconds)
			require.NotNil(t, info.UpdatedAt)
			require.Equal(t, 0, calls["POST /api/panel/vms/slot/probe"])
			info, err = usage.GetUsage(context.Background(), account.ID, true)
			require.NoError(t, err)
			require.Empty(t, info.Error)
			require.Equal(t, 10.0, info.FiveHour.Utilization)
			require.Equal(t, 20.0, info.SevenDay.Utilization)
			require.Equal(t, 1, calls["POST /api/panel/vms/slot/probe"])
			batch, failures, err := usage.GetUsageBatch(context.Background(), []int64{account.ID}, true)
			require.NoError(t, err)
			require.Empty(t, failures)
			require.Equal(t, 10.0, batch[account.ID].FiveHour.Utilization)
			if platform == PlatformAnthropic {
				info, err = usage.GetPassiveUsage(context.Background(), account.ID)
				require.NoError(t, err)
				require.Equal(t, 25.0, info.FiveHour.Utilization)
			}
		})
	}
}

func TestVM2APIUsageProbeFailureKeepsRemoteSnapshot(t *testing.T) {
	vm, account, calls := vm2apiUsageFixture(t, PlatformOpenAI, http.StatusBadGateway)
	usage := &AccountUsageService{vm2apiService: vm, cache: NewUsageCache()}
	info, err := usage.GetUsageForAccount(context.Background(), account, true)
	require.NoError(t, err)
	require.NotEmpty(t, info.Error)
	require.Equal(t, 25.0, info.FiveHour.Utilization)
	require.Equal(t, 50.0, info.SevenDay.Utilization)
	require.NotContains(t, info.Error, "secret-token")
	require.Equal(t, 1, calls["POST /api/panel/vms/slot/probe"])
}

func TestVM2APIUsageRejectsUnavailableOrChangedBinding(t *testing.T) {
	for _, scenario := range []string{"missing_service", "disabled_connection", "changed_connection", "deleted", "wrong_owner", "wrong_platform", "no_binding"} {
		t.Run(scenario, func(t *testing.T) {
			vm, account, _ := vm2apiUsageFixture(t, PlatformOpenAI, http.StatusOK)
			repo := vm.repo.(*vm2apiMemoryRepo)
			switch scenario {
			case "missing_service":
				vm = nil
			case "disabled_connection":
				repo.connection.Enabled = false
			case "changed_connection":
				repo.binding.ConnectionID = "other"
			case "deleted":
				repo.deleted = true
			case "wrong_owner":
				repo.connection.TenantUserID = "other"
			case "wrong_platform":
				account.Platform = PlatformAnthropic
			case "no_binding":
				repo.binding = nil
			}
			// 未提供本地 token/client/fetcher；任何直连回退会触发失败或 panic。
			usage := &AccountUsageService{vm2apiService: vm, cache: NewUsageCache()}
			_, err := usage.GetUsageForAccount(context.Background(), account, true)
			require.Error(t, err)
		})
	}
}

func TestVM2APIUsageStoppedAccountRemainsQueryable(t *testing.T) {
	vm, account, _ := vm2apiUsageFixture(t, PlatformOpenAI, http.StatusOK)
	account.Schedulable, account.Status = false, StatusError
	vm.repo.(*vm2apiMemoryRepo).binding.ObservedState = "stopped"
	info, err := (&AccountUsageService{vm2apiService: vm}).GetUsageForAccount(context.Background(), account, true)
	require.NoError(t, err)
	require.Equal(t, 10.0, info.FiveHour.Utilization)
	require.Equal(t, StatusError, account.Status)
	require.False(t, account.Schedulable)
}

type vm2apiUsageGuardRepo struct{ AccountRepository }

func (vm2apiUsageGuardRepo) VM2APIExecutionBlocked(context.Context, int64) (bool, error) {
	return true, nil
}

func TestVM2APIUsageLocalProbesRejectStaleAccountAfterHandoff(t *testing.T) {
	local := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth,
		Credentials: map[string]any{"access_token": "stale-token"}}
	usage := &AccountUsageService{accountRepo: vm2apiUsageGuardRepo{}}
	_, err := usage.probeOpenAICodexSnapshot(context.Background(), local)
	require.ErrorIs(t, err, ErrVM2APIDirectExecution)
	local.Platform = PlatformAnthropic
	_, err = usage.fetchOAuthUsageRaw(context.Background(), local)
	require.ErrorIs(t, err, ErrVM2APIDirectExecution)
}

func TestVM2APIUsageProgressPreservesZeroAndExpiredReset(t *testing.T) {
	zero := 0.0
	expired := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	window := vm2apiUsageProgress(&zero, expired)
	require.NotNil(t, window)
	require.Zero(t, window.Utilization)
	require.Zero(t, window.RemainingSeconds)
	require.NotNil(t, window.ResetsAt)
	require.Nil(t, vm2apiUsageProgress(nil, expired))
}

func TestVM2APIUsageDisabledFeatureNeverCallsRemote(t *testing.T) {
	vm, account, calls := vm2apiUsageFixture(t, PlatformOpenAI, http.StatusOK)
	vm.repo = &vm2apiFeatureMemoryRepo{vm2apiMemoryRepo: vm.repo.(*vm2apiMemoryRepo), enabled: false}
	_, err := (&AccountUsageService{vm2apiService: vm}).GetUsageForAccount(context.Background(), account, true)
	require.ErrorIs(t, err, ErrVM2APINotReady)
	require.Empty(t, calls)
}

func TestVM2APIUsageExpiredOpenAIWindowsMatchLocalDisplay(t *testing.T) {
	vm, account, _ := vm2apiUsageFixture(t, PlatformOpenAI, http.StatusBadGateway, -time.Hour)
	info, err := (&AccountUsageService{vm2apiService: vm}).GetUsageForAccount(context.Background(), account, true)
	require.NoError(t, err)
	require.NotEmpty(t, info.Error)
	require.Zero(t, info.FiveHour.Utilization)
	require.Zero(t, info.SevenDay.Utilization)
	require.Zero(t, info.FiveHour.RemainingSeconds)
}

func TestVM2APIUsageProbeCacheIsSeparateFromLocalAndConnection(t *testing.T) {
	account := &Account{ID: 1, Extra: map[string]any{VM2APIConnectionIDExtraKey: "first"}}
	usage := &AccountUsageService{cache: NewUsageCache()}
	usage.cache.openAIProbeCache.Store(account.ID, time.Now())
	require.True(t, usage.shouldProbeVM2APIUsage(account))
	require.False(t, usage.shouldProbeVM2APIUsage(account))
	account.Extra[VM2APIConnectionIDExtraKey] = "second"
	require.True(t, usage.shouldProbeVM2APIUsage(account))
}

func vm2apiUsageFixture(t *testing.T, platform string, probeStatus int, resetOffset ...time.Duration) (*VM2APIService, *Account, map[string]int) {
	t.Helper()
	calls := map[string]int{}
	offset := time.Hour
	if len(resetOffset) > 0 {
		offset = resetOffset[0]
	}
	reset := time.Now().Add(offset).UTC().Format(time.RFC3339)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		require.Equal(t, "Bearer management-test", req.Header.Get("Authorization"))
		calls[req.Method+" "+req.URL.Path]++
		var data any
		switch req.URL.Path {
		case "/api/panel/vms/slot":
			data = map[string]any{"vm": map[string]any{"id": "slot", "platform": platform,
				"last_probe":     map[string]any{"at": time.Now().UTC().Format(time.RFC3339), "ok": true, "source": "oauth_usage"},
				"utilization_5h": 0.25, "utilization_7d": 0.5, "reset_5h": reset, "reset_7d": reset}}
		case "/admin/vms/slot":
			data = map[string]any{"vm": map[string]any{"id": "slot", "platform": platform, "owner_user_id": "tenant"}}
		case "/api/panel/vms/slot/probe":
			require.Equal(t, http.MethodPost, req.Method)
			if probeStatus != http.StatusOK {
				w.WriteHeader(probeStatus)
				_, _ = w.Write([]byte(`{"error":"secret-token"}`))
				return
			}
			data = map[string]any{"ok": true, "vm_id": "slot", "probed_at": time.Now().UTC().Format(time.RFC3339),
				"five_hour": map[string]any{"utilization": 0.1, "resets_at": reset},
				"seven_day": map[string]any{"utilization": 0.2, "resets_at": reset}}
		default:
			t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": data})
	}))
	t.Cleanup(server.Close)
	account := &Account{ID: 1, Platform: platform, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
		Extra: map[string]any{AccountExecutionModeExtraKey: "vm2api", VM2APIConnectionIDExtraKey: "conn"}}
	repo := &vm2apiMemoryRepo{account: account,
		connection: &VM2APIConnection{ID: "conn", BaseURL: server.URL, Enabled: true, TenantUserID: "tenant", ManagementKeyCiphertext: "cipher:management-test"},
		binding:    &VM2APIAccountBinding{ConnectionID: "conn", VMID: "slot", DesiredState: "ready", ObservedState: "ready"}}
	return NewVM2APIService(repo, vm2apiTestEncryptor{}), account, calls
}
