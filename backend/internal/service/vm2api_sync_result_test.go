package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestVM2APISyncFailureClassification(t *testing.T) {
	for _, test := range []struct {
		name, observed, code, state string
		err                         error
		mutated, retryable          bool
	}{
		{"ready_rate_limit", "ready", "rate_limited", "ready", &vm2apiHTTPError{Status: 429}, false, true},
		{"initial_rate_limit", "pending", "rate_limited", "retrying", &vm2apiHTTPError{Status: 429}, false, true},
		{"mutation_rate_limit", "ready", "rate_limited", "retrying", &vm2apiHTTPError{Status: 429}, true, true},
		{"ready_timeout", "ready", "timeout", "ready", context.DeadlineExceeded, false, true},
		{"ready_upstream_failure", "ready", "upstream_unavailable", "ready", &vm2apiHTTPError{Status: 503}, false, true},
		{"unauthorized", "ready", "unauthorized", "error", &vm2apiHTTPError{Status: 401}, false, false},
		{"unknown", "ready", "sync_failed", "error", errors.New("password=DO_NOT_EXPOSE"), false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			work := &VM2APIWork{Binding: &VM2APIAccountBinding{ObservedState: test.observed}, MutationStarted: test.mutated}
			delay, message := vm2apiWorkResult(work, test.err, time.Now())
			diagnostic := VM2APIDecodeSyncError(message)
			require.NotNil(t, diagnostic)
			require.Equal(t, test.code, diagnostic.Code)
			require.Equal(t, test.retryable, diagnostic.Retryable)
			require.Equal(t, test.state, VM2APIFailureState(message))
			require.GreaterOrEqual(t, delay, 30*time.Second)
			require.NotContains(t, message, "DO_NOT_EXPOSE")
		})
	}
}

func TestVM2APISyncRetryAfterAndSuccessInterval(t *testing.T) {
	now := time.Now()
	work := &VM2APIWork{Binding: &VM2APIAccountBinding{ObservedState: "ready"}}
	delay, message := vm2apiWorkResult(work, &vm2apiHTTPError{Status: 429, RetryAfter: 4 * time.Minute}, now)
	require.Equal(t, 4*time.Minute, delay)
	require.WithinDuration(t, now.Add(delay), *VM2APIDecodeSyncError(message).NextRetryAt, time.Second)
	delay, message = vm2apiWorkResult(work, nil, now)
	require.Equal(t, 2*time.Minute, delay)
	require.Empty(t, message)
}

func TestVM2APIBindingJSONSeparatesSyncFailureAndKeepsRecoveredHistory(t *testing.T) {
	now := time.Now().UTC()
	work := &VM2APIWork{Binding: &VM2APIAccountBinding{ObservedState: "ready"}}
	_, message := vm2apiWorkResult(work, &vm2apiHTTPError{Status: 429, Stage: "inspect_vm"}, now)
	binding := VM2APIAccountBinding{ObservedState: "ready", LastError: message, KeyCiphertext: "SECRET_KEY", HandoffCiphertext: "SECRET_OAUTH"}
	for _, recovered := range []bool{false, true} {
		if recovered {
			later := now.Add(time.Minute)
			binding.LastSyncAt = &later
			work.Binding.LastError = message
			_, binding.LastError = vm2apiWorkResult(work, nil, now.Add(time.Minute))
		}
		raw, err := json.Marshal(binding)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "SECRET_")
		var view map[string]any
		require.NoError(t, json.Unmarshal(raw, &view))
		require.Equal(t, "ready", view["observed_state"])
		require.Contains(t, view["last_error"], "HTTP 429")
		diagnostic := view["sync_error"].(map[string]any)
		require.Equal(t, "inspect_vm", diagnostic["stage"])
		if recovered {
			require.Equal(t, "ok", view["sync_status"])
			require.NotContains(t, diagnostic, "next_retry_at")
		} else {
			require.Equal(t, "retrying", view["sync_status"])
			require.Contains(t, diagnostic, "next_retry_at")
		}
	}
}

func TestVM2APIReadyHealthCheckAvoidsRepeatedRemoteMutations(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	require.NoError(t, s.processWork(context.Background(), work))
	remote.requests = nil
	require.NoError(t, s.processWork(context.Background(), vm2apiLifecycleWork(repo)))
	// 技术租户已在开通时确认过，巡检复用结论：VM 详情、属主摘要、密钥列表、一次 reveal。
	require.Equal(t, []string{"GET /api/panel/vms/slot", "GET /admin/vms/slot", "GET /api/panel/api-keys", "POST /api/panel/api-keys/key-1/reveal"}, remote.requests)
	for _, request := range remote.requests {
		require.NotContains(t, request, "PATCH")
		require.NotContains(t, request, "/schedulable")
		require.NotContains(t, request, "/start")
	}
	// 紧接着的下一轮巡检：密钥列表和 reveal 结论都在有效期内，只读 VM 状态。
	remote.requests = nil
	require.NoError(t, s.processWork(context.Background(), vm2apiLifecycleWork(repo)))
	require.Equal(t, []string{"GET /api/panel/vms/slot", "GET /admin/vms/slot"}, remote.requests)
	require.Equal(t, 1, remote.imported)
	require.Equal(t, 1, remote.started)
}

func TestVM2APIReadyCheckStillRejectsChangedOwnerAndKey(t *testing.T) {
	for _, kind := range []string{"owner", "key_scope", "key_secret"} {
		t.Run(kind, func(t *testing.T) {
			s, repo, remote, work := vm2apiFixture(t)
			require.NoError(t, s.processWork(context.Background(), work))
			switch kind {
			case "owner":
				remote.vm.OwnerUserID = "other"
			case "key_scope":
				remote.key.AllowedVMs = []string{"other"}
			case "key_secret":
				remote.plainKey = "changed-secret"
			}
			work = vm2apiLifecycleWork(repo)
			err := s.processWork(context.Background(), work)
			require.Error(t, err)
			_, message := vm2apiWorkResult(work, err, time.Now())
			require.Equal(t, "error", VM2APIFailureState(message))
		})
	}
}

func TestVM2APITransientInspectionFailuresKeepConfirmedAccountUsable(t *testing.T) {
	for _, path := range []string{"/api/panel/users", "/api/panel/vms/slot", "/admin/vms/slot", "/api/panel/api-keys", "/api/panel/api-keys/key-1/reveal"} {
		t.Run(path, func(t *testing.T) {
			s, repo, remote, work := vm2apiFixture(t)
			require.NoError(t, s.processWork(context.Background(), work))
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == path {
					w.WriteHeader(429)
					return
				}
				remote.serve(t, w, r)
			}))
			defer server.Close()
			repo.connection.BaseURL = server.URL
			work = vm2apiLifecycleWork(repo)
			err := s.processWork(context.Background(), work)
			require.Error(t, err)
			_, message := vm2apiWorkResult(work, err, time.Now())
			require.Equal(t, "ready", VM2APIFailureState(message))
			repo.binding.LastError = message
			_, err = s.ResolveAccount(context.Background(), repo.account)
			require.NoError(t, err)
		})
	}
}

func TestVM2APIMutationUncertaintyAndConfirmedUnavailableCannotPreserveReady(t *testing.T) {
	for _, kind := range []string{"mutation_timeout", "proxy_unavailable", "key_disabled_then_rate_limit"} {
		t.Run(kind, func(t *testing.T) {
			s, repo, remote, work := vm2apiFixture(t)
			require.NoError(t, s.processWork(context.Background(), work))
			work = vm2apiLifecycleWork(repo)
			var err error
			switch kind {
			case "mutation_timeout":
				err = s.mutate(context.Background(), work, func(context.Context) error { return context.DeadlineExceeded })
			case "proxy_unavailable":
				remote.proxyUnavailable = true
				err = s.processWork(context.Background(), work)
			case "key_disabled_then_rate_limit":
				remote.key.Status = "disabled"
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/api/panel/api-keys/key-1/reveal" {
						w.WriteHeader(429)
						return
					}
					remote.serve(t, w, r)
				}))
				defer server.Close()
				repo.connection.BaseURL = server.URL
				err = s.processWork(context.Background(), work)
			}
			require.Error(t, err)
			_, message := vm2apiWorkResult(work, err, time.Now())
			require.Equal(t, "retrying", VM2APIFailureState(message))
		})
	}
}

func TestVM2APIOldErrorBindingRecoversThroughReadOnlyValidation(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	require.NoError(t, s.processWork(context.Background(), work))
	repo.binding.ObservedState, repo.binding.LastError = "error", "vm2api 管理接口返回 HTTP 429"
	remote.requests = nil
	work = vm2apiLifecycleWork(repo)
	require.NoError(t, s.processWork(context.Background(), work))
	require.Equal(t, "ready", repo.binding.ObservedState)
	require.Len(t, remote.requests, 4)
	require.NotContains(t, remote.requests, "GET /api/panel/users")
	_, message := vm2apiWorkResult(work, nil, time.Now())
	require.True(t, VM2APIDecodeSyncError(message).Recovered)
	require.Contains(t, VM2APIDecodeSyncError(message).Message, "HTTP 429")
}

func TestVM2APISyncRecoveryDoesNotDependOnDatabaseClock(t *testing.T) {
	now := time.Now()
	work := &VM2APIWork{Binding: &VM2APIAccountBinding{ObservedState: "ready"}}
	_, work.Binding.LastError = vm2apiWorkResult(work, &vm2apiHTTPError{Status: 429}, now)
	_, work.Binding.LastError = vm2apiWorkResult(work, nil, now.Add(time.Second))
	earlier := now.Add(-time.Hour)
	work.Binding.LastSyncAt = &earlier
	status, diagnostic, _ := work.Binding.syncStatus()
	require.Equal(t, "ok", status)
	require.Nil(t, diagnostic.NextRetryAt)
}

func TestVM2APIRequeuedBindingKeepsRecoveredMessageReadable(t *testing.T) {
	work := &VM2APIWork{Binding: &VM2APIAccountBinding{ObservedState: "ready"}}
	_, work.Binding.LastError = vm2apiWorkResult(work, &vm2apiHTTPError{Status: 429}, time.Now())
	_, work.Binding.LastError = vm2apiWorkResult(work, nil, time.Now())
	work.Binding.ObservedState = "pending"
	status, diagnostic, message := work.Binding.syncStatus()
	require.Equal(t, "pending", status)
	require.True(t, diagnostic.Recovered)
	require.Equal(t, "vm2api 管理接口返回 HTTP 429", message)
}
