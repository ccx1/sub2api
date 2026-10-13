package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// 1.3.150 源码和 1.3.152 compare 中保持相同的真实 JSON 契约。
func TestVM2APIClientRealVMDetailContract(t *testing.T) {
	for _, platform := range []string{PlatformAnthropic, PlatformOpenAI} {
		t.Run(platform, func(t *testing.T) {
			health := "rust_health"
			if platform == PlatformOpenAI {
				health = "codex_health"
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/panel/vms/slot" {
					json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": map[string]any{
						"vm":     map[string]any{"id": "slot", "platform": platform, "kernel": "ubuntu-24.04", "has_token": true, "status": "running", "schedulable": true},
						"kernel": map[string]any{health: map[string]any{"process_up": true, "reachable": true, "status": 200}},
					}})
					return
				}
				require.Equal(t, "/admin/vms/slot", r.URL.Path)
				json.NewEncoder(w).Encode(map[string]any{"vm": map[string]any{"id": "slot", "platform": platform, "kernel": "ubuntu-24.04", "owner_user_id": "tenant"}, "active": false})
			}))
			defer server.Close()
			client, err := newVM2APIClient(&VM2APIConnection{BaseURL: server.URL, ManagementKeyCiphertext: "cipher:master-test"}, vm2apiTestEncryptor{})
			require.NoError(t, err)
			reply, err := client.vm(context.Background(), "slot")
			require.NoError(t, err)
			require.Equal(t, "ubuntu-24.04", reply.VM.Kernel)
			require.Equal(t, "tenant", reply.VM.OwnerUserID)
			require.True(t, reply.kernelReady())
		})
	}
}

func TestVM2APIProvisionRequiresLiveKernelBeforeEnablingKey(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	remote.kernelNeverReady = true
	require.ErrorContains(t, s.processWork(context.Background(), work), "运行与调度")
	require.Equal(t, "disabled", remote.key.Status)
	require.False(t, repo.completed)
}

func TestVM2APIStopRequiresContainerHaltAndKernelExit(t *testing.T) {
	for _, failure := range []string{"kernel", "halt"} {
		t.Run(failure, func(t *testing.T) {
			s, repo, remote, work := vm2apiFixture(t)
			require.NoError(t, s.processWork(context.Background(), work))
			repo.account.Status = StatusDisabled
			repo.binding.DesiredState, work.Binding.DesiredState = "stopped", "stopped"
			remote.kernelStaysUpAfterStop = failure == "kernel"
			remote.invalidHalt = failure == "halt"
			require.ErrorContains(t, s.processWork(context.Background(), work), "停止")
			require.NotEqual(t, "stopped", repo.binding.ObservedState)
			require.Equal(t, "disabled", remote.key.Status)
		})
	}
}

func TestVM2APIKeyStatusMustBeConfirmed(t *testing.T) {
	s, _, remote, work := vm2apiFixture(t)
	remote.patchIgnoresStatus = true
	require.ErrorContains(t, s.processWork(context.Background(), work), "密钥状态")
	require.Zero(t, remote.started)
}

func TestVM2APIKeyScopeMustMatchBeforeCleanup(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	require.NoError(t, s.processWork(context.Background(), work))
	remote.key.AllowedVMs = append(remote.key.AllowedVMs, "another-slot")
	repo.deleted = true
	repo.binding.DesiredState, work.Binding.DesiredState = "deleted", "deleted"
	require.ErrorContains(t, s.processWork(context.Background(), work), "scope")
	require.NotNil(t, remote.key)
	require.Equal(t, "stopped", remote.vm.Status)
	require.Zero(t, remote.deleted)
}

func TestVM2APIKeyDeleteMustBeConfirmed(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	require.NoError(t, s.processWork(context.Background(), work))
	remote.deleteKeyIgnored = true
	repo.deleted = true
	repo.binding.DesiredState, work.Binding.DesiredState = "deleted", "deleted"
	require.ErrorContains(t, s.processWork(context.Background(), work), "密钥删除")
	require.NotNil(t, remote.key)
	require.NotEqual(t, "deleted", repo.binding.ObservedState)
	require.Zero(t, remote.deleted)
}

func TestVM2APIActiveDeletionKeepsTombstoneWithoutChangingUnknownVM(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	require.NoError(t, s.processWork(context.Background(), work))
	remote.vm.Active, remote.deleteActiveConflict = true, true
	repo.deleted = true
	repo.binding.DesiredState, work.Binding.DesiredState = "deleted", "deleted"
	require.ErrorContains(t, s.processWork(context.Background(), work), "活动槽")
	require.NotNil(t, remote.vm)
	require.Equal(t, "stopped", remote.vm.Status)
	require.Nil(t, remote.key)
	require.NotEmpty(t, repo.binding.KeyCiphertext)
	for _, request := range remote.requests {
		require.False(t, strings.Contains(request, "/activate"))
	}
	remote.vm.Active = false
	require.NoError(t, s.processWork(context.Background(), work))
	require.Equal(t, "deleted", repo.binding.ObservedState)
}

func TestVM2APICleanupNeverStopsAnotherOwnersVM(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	require.NoError(t, s.processWork(context.Background(), work))
	remote.vm.OwnerUserID = "other-owner"
	repo.deleted = true
	repo.binding.DesiredState, work.Binding.DesiredState = "deleted", "deleted"
	require.ErrorContains(t, s.processWork(context.Background(), work), "属主不匹配")
	require.Zero(t, remote.stopped)
	require.Zero(t, remote.deleted)
	require.Equal(t, "running", remote.vm.Status)
}

func TestVM2APIKernelStatusDoesNotAssumeMissingMeansStopped(t *testing.T) {
	var reply vm2apiVMReply
	require.NoError(t, json.Unmarshal([]byte(`{"vm":{"id":"slot","platform":"openai","status":"stopped","kernel":"ubuntu-24.04"},"kernel":{"codex_health":{"reachable":false}}}`), &reply))
	require.False(t, reply.kernelStopped())
	require.False(t, reply.kernelReady())
}
