//go:build unit

package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func vm2apiSafetyIntercept(t *testing.T, repo *vm2apiMemoryRepo, remote *vm2apiTestRemote, intercept func(http.ResponseWriter, *http.Request) bool) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !intercept(w, r) {
			remote.serve(t, w, r)
		}
	}))
	t.Cleanup(server.Close)
	repo.connection.BaseURL = server.URL
}

func vm2apiSafetyResult(t *testing.T, work *VM2APIWork, err error) *VM2APISyncError {
	t.Helper()
	require.Error(t, err)
	_, message := vm2apiWorkResult(work, err, time.Now().UTC())
	diagnostic := VM2APIDecodeSyncError(message)
	require.NotNil(t, diagnostic)
	return diagnostic
}

type vm2apiSafetyReadStage struct{ path, stage string }

func vm2apiSafetyReadFailure(t *testing.T, target vm2apiSafetyReadStage, kind string) {
	t.Helper()
	s, repo, remote, work := vm2apiFixture(t)
	require.NoError(t, s.processWork(context.Background(), work))
	release := make(chan struct{})
	vm2apiSafetyIntercept(t, repo, remote, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != target.path {
			return false
		}
		if kind == "timeout" {
			<-release
		} else {
			w.WriteHeader(http.StatusTooManyRequests)
		}
		return true
	})
	work = vm2apiLifecycleWork(repo)
	ctx := context.Background()
	var cancel context.CancelFunc = func() {}
	if kind == "timeout" {
		ctx, cancel = context.WithTimeout(ctx, 500*time.Millisecond)
	}
	err := s.processWork(ctx, work)
	cancel()
	close(release)
	diagnostic := vm2apiSafetyResult(t, work, err)
	require.True(t, diagnostic.PreserveReady)
	require.True(t, diagnostic.Retryable)
	require.False(t, work.MutationStarted)
	require.Equal(t, target.stage, diagnostic.Stage)
	if kind == "rate_limit" {
		require.Equal(t, "rate_limited", diagnostic.Code)
	} else {
		require.Equal(t, "timeout", diagnostic.Code)
	}
	_, message := vm2apiWorkResult(work, err, time.Now())
	repo.binding.ObservedState = VM2APIFailureState(message)
	require.Equal(t, "ready", repo.binding.ObservedState)
	_, err = s.ResolveAccount(context.Background(), repo.account)
	require.NoError(t, err)
}

func TestVM2APIReadyReadFailuresPreserveReadiness(t *testing.T) {
	stages := []vm2apiSafetyReadStage{
		{"/api/panel/users", "validate_tenant"},
		{"/api/panel/vms/slot", "inspect_vm"},
		{"/admin/vms/slot", "verify_owner"},
		{"/api/panel/api-keys", "verify_key"},
		{"/api/panel/api-keys/key-1/reveal", "verify_key"},
	}
	for _, stage := range stages {
		for _, kind := range []string{"rate_limit", "timeout"} {
			t.Run(stage.stage+stage.path+"/"+kind, func(t *testing.T) {
				vm2apiSafetyReadFailure(t, stage, kind)
			})
		}
	}
}

func TestVM2APIInitialRateLimitRemainsUnavailable(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	vm2apiSafetyIntercept(t, repo, remote, func(w http.ResponseWriter, r *http.Request) bool {
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	})
	err := s.processWork(context.Background(), work)
	diagnostic := vm2apiSafetyResult(t, work, err)
	require.True(t, diagnostic.Retryable)
	require.False(t, diagnostic.PreserveReady)
	_, message := vm2apiWorkResult(work, err, time.Now())
	repo.binding.ObservedState = VM2APIFailureState(message)
	require.Equal(t, "retrying", repo.binding.ObservedState)
	_, err = s.ResolveAccount(context.Background(), repo.account)
	require.ErrorIs(t, err, ErrVM2APINotReady)
	require.Zero(t, remote.created)
}

func TestVM2APIDisabledKeyThenRateLimitCannotPreserveReadiness(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	require.NoError(t, s.processWork(context.Background(), work))
	remote.key.Status = "disabled"
	vm2apiSafetyIntercept(t, repo, remote, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/api/panel/api-keys/key-1/reveal" {
			return false
		}
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	})
	work = vm2apiLifecycleWork(repo)
	diagnostic := vm2apiSafetyResult(t, work, s.processWork(context.Background(), work))
	require.Equal(t, "rate_limited", diagnostic.Code)
	require.True(t, work.ReadinessLost)
	require.False(t, diagnostic.PreserveReady)
	require.False(t, work.MutationStarted)
	require.Equal(t, "disabled", remote.key.Status)
}

func TestVM2APIStoppedVMRepairTimeoutCannotPreserveReadiness(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	require.NoError(t, s.processWork(context.Background(), work))
	remote.vm.Status, remote.kernelUp = "stopped", false
	vm2apiSafetyIntercept(t, repo, remote, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/api/panel/vms/slot/start" {
			return false
		}
		// 服务端可能已完成写入，只是响应在网关超时。
		remote.vm.Status, remote.kernelUp = "running", true
		w.WriteHeader(http.StatusGatewayTimeout)
		return true
	})
	work = vm2apiLifecycleWork(repo)
	diagnostic := vm2apiSafetyResult(t, work, s.processWork(context.Background(), work))
	require.Equal(t, "upstream_unavailable", diagnostic.Code)
	require.Equal(t, "start_vm", diagnostic.Stage)
	require.True(t, work.ReadinessLost)
	require.True(t, work.MutationStarted)
	require.False(t, diagnostic.PreserveReady)
}

func TestVM2APIManagementClientsShareCooldownAndSeparateCredentials(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") == "Bearer master-test" {
			w.Header().Set("Retry-After", "90")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(server.Close)
	s := NewVM2APIService(nil, vm2apiTestEncryptor{})
	connection := &VM2APIConnection{ID: "conn", BaseURL: server.URL, ManagementKeyCiphertext: "cipher:master-test"}
	first, err := s.managementClient(connection)
	require.NoError(t, err)
	second, err := s.managementClient(connection)
	require.NoError(t, err)
	err = first.call(context.Background(), http.MethodGet, "/users", nil, nil)
	require.True(t, vm2apiHasStatus(err, http.StatusTooManyRequests))
	err = second.call(context.Background(), http.MethodGet, "/api-keys", nil, nil)
	require.True(t, vm2apiHasStatus(err, http.StatusTooManyRequests))
	require.Equal(t, "verify_key", vm2apiDescribeError(err).Stage)
	require.Equal(t, int32(1), requests.Load(), "冷却期间另一个客户端不能继续发请求")
	other := *connection
	other.ID, other.ManagementKeyCiphertext = "other", "cipher:other-key"
	isolated, err := s.managementClient(&other)
	require.NoError(t, err)
	require.NoError(t, isolated.call(context.Background(), http.MethodGet, "/users", nil, nil))
	require.Equal(t, int32(2), requests.Load())
}

func TestVM2APILegacyErrorRecoversWithReadOnlyInspection(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	require.NoError(t, s.processWork(context.Background(), work))
	repo.binding.ObservedState = "error"
	repo.binding.LastError = "vm2api 管理接口返回 HTTP 429"
	remote.requests = nil
	work = vm2apiLifecycleWork(repo)
	require.NoError(t, s.processWork(context.Background(), work))
	require.Equal(t, "ready", repo.binding.ObservedState)
	// 技术租户在开通时已确认，巡检复用结论：VM 详情、属主摘要、密钥列表、一次 reveal。
	require.Len(t, remote.requests, 4)
	require.NotContains(t, remote.requests, "GET /api/panel/users")
	require.False(t, work.MutationStarted)
	_, message := vm2apiWorkResult(work, nil, time.Now())
	diagnostic := VM2APIDecodeSyncError(message)
	require.NotNil(t, diagnostic)
	require.True(t, diagnostic.Recovered)
	require.Contains(t, diagnostic.Message, "HTTP 429")
	require.Equal(t, 1, remote.imported)
	require.Equal(t, 1, remote.started)
	_, err := s.ResolveAccount(context.Background(), repo.account)
	require.NoError(t, err)
}

func TestVM2APIUnavailableProxyCannotPreserveReadiness(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	require.NoError(t, s.processWork(context.Background(), work))
	remote.proxyUnavailable = true
	work = vm2apiLifecycleWork(repo)
	diagnostic := vm2apiSafetyResult(t, work, s.processWork(context.Background(), work))
	require.Equal(t, "proxy_unavailable", diagnostic.Code)
	require.Equal(t, "configure_proxy", diagnostic.Stage)
	require.True(t, diagnostic.Retryable)
	require.False(t, diagnostic.PreserveReady)
	require.False(t, work.MutationStarted)
}

func TestVM2APIUnhealthyDetailThenOwnerRateLimitCannotPreserveReadiness(t *testing.T) {
	for _, kind := range []string{"stopped", "credentials", "proxy", "identity"} {
		t.Run(kind, func(t *testing.T) {
			s, repo, remote, work := vm2apiFixture(t)
			require.NoError(t, s.processWork(context.Background(), work))
			switch kind {
			case "stopped":
				remote.vm.Status = "stopped"
			case "credentials":
				remote.vm.HasToken = false
			case "proxy":
				remote.proxyUnavailable = true
			case "identity":
				remote.vm.ID = "other"
			}
			vm2apiSafetyIntercept(t, repo, remote, func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path != "/admin/vms/slot" {
					return false
				}
				w.WriteHeader(http.StatusTooManyRequests)
				return true
			})
			work = vm2apiLifecycleWork(repo)
			diagnostic := vm2apiSafetyResult(t, work, s.processWork(context.Background(), work))
			require.Equal(t, "rate_limited", diagnostic.Code)
			require.True(t, work.ReadinessLost)
			require.False(t, diagnostic.PreserveReady)
		})
	}
}
