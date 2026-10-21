package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type vm2apiTestEncryptor struct{}

func (vm2apiTestEncryptor) Encrypt(v string) (string, error) { return "cipher:" + v, nil }
func (vm2apiTestEncryptor) Decrypt(v string) (string, error) {
	if !strings.HasPrefix(v, "cipher:") {
		return "", errors.New("bad cipher")
	}
	return strings.TrimPrefix(v, "cipher:"), nil
}

type vm2apiMemoryRepo struct {
	connection         *VM2APIConnection
	binding            *VM2APIAccountBinding
	account            *Account
	deleted, completed bool
	// others 是同一实例里其它账号的绑定，用来验证跨账号的重复托管判断。
	others []VM2APIAccountBinding
}

func (r *vm2apiMemoryRepo) ListConnections(context.Context) ([]VM2APIConnection, error) {
	return []VM2APIConnection{*r.connection}, nil
}
func (r *vm2apiMemoryRepo) GetConnection(context.Context, string) (*VM2APIConnection, error) {
	return r.connection, nil
}
func (r *vm2apiMemoryRepo) SaveConnection(_ context.Context, c *VM2APIConnection) error {
	r.connection = c
	return nil
}
func (r *vm2apiMemoryRepo) ListAccountBindings(context.Context) ([]VM2APIAccountBinding, error) {
	return append([]VM2APIAccountBinding{*r.binding}, r.others...), nil
}
func (r *vm2apiMemoryRepo) GetBinding(context.Context, int64) (*VM2APIAccountBinding, error) {
	if r.binding == nil {
		return nil, nil
	}
	b := *r.binding
	return &b, nil
}
func (r *vm2apiMemoryRepo) DiscoverAccounts(context.Context) error { return nil }
func (r *vm2apiMemoryRepo) ClaimWork(context.Context, string, time.Duration, []string) (*VM2APIWork, error) {
	return nil, nil
}
func (r *vm2apiMemoryRepo) CurrentAccount(context.Context, int64) (*VM2APIAccountState, error) {
	return &VM2APIAccountState{Account: r.account, Deleted: r.deleted}, nil
}
func (r *vm2apiMemoryRepo) SaveBinding(_ context.Context, l VM2APILease, b *VM2APIAccountBinding) error {
	if l.Generation != r.binding.Generation {
		return ErrVM2APIChanged
	}
	copy := *b
	r.binding = &copy
	return nil
}
func (r *vm2apiMemoryRepo) CompleteReady(ctx context.Context, l VM2APILease, b *VM2APIAccountBinding) error {
	if VM2APIEffectiveDesiredState(&VM2APIAccountState{Account: r.account, Deleted: r.deleted}, r.connection) != "ready" {
		return ErrVM2APIChanged
	}
	if err := r.SaveBinding(ctx, l, b); err != nil {
		return err
	}
	r.completed = true
	for _, key := range []string{"access_token", "refresh_token", "id_token"} {
		delete(r.account.Credentials, key)
	}
	return nil
}
func (r *vm2apiMemoryRepo) FinishWork(context.Context, VM2APILease, time.Duration, string) error {
	return nil
}
func (r *vm2apiMemoryRepo) ReconcileAccount(context.Context, int64) error { return nil }

type vm2apiTestRemote struct {
	createRequest                                                   map[string]any
	proxyID, timezone                                               string
	allocated                                                       int
	poolEmpty, deferAllocation, allocationMissing, proxyUnavailable bool
	vm                                                              *vm2apiVM
	key                                                             *vm2apiKey
	plainKey                                                        string
	created, imported, started, stopped, deleted                    int
	requests                                                        []string
	beforeStart                                                     func()
	loseKeyReply                                                    bool
	failKeyDisable                                                  bool
	kernelUp, kernelNeverReady, kernelStaysUpAfterStop              bool
	invalidHalt, deleteActiveConflict                               bool
	patchIgnoresStatus, deleteKeyIgnored                            bool
	// 建 VM 失败：createFailStatus 非零时按该状态码和错误码拒绝，不创建。
	createFailStatus int
	createFailCode   string
	// 导入：expectAccess 是期望推送的 access_token；importFailure 在 vm2api 处理请求后（applied 为真时凭据已写入）
	// 返回 HTTP 状态码，0 表示正常，-1 表示直接断开连接（响应丢失）。
	expectAccess   string
	importFailure  int
	importApplies  bool
	lastImport     map[string]any
	importBodies   []map[string]any
	vmEmail        string
	vmOrgUUID      string
	vmHasRefresh   bool
	vmExpiresMs    int64
	vmConcurrency  int
	vmPatches      []map[string]any
	keyConcurPatch int
}

func (r *vm2apiTestRemote) serve(t *testing.T, w http.ResponseWriter, req *http.Request) {
	if req.Header.Get("Authorization") != "Bearer master-test" {
		w.WriteHeader(401)
		return
	}
	r.requests = append(r.requests, req.Method+" "+req.URL.Path)
	var body map[string]any
	if req.Body != nil {
		_ = json.NewDecoder(req.Body).Decode(&body)
	}
	path := strings.TrimPrefix(req.URL.Path, "/api/panel")
	out := map[string]any{"ok": true}
	switch {
	case path == "/admin/vms/slot" && req.Method == http.MethodGet:
		if r.vm == nil {
			w.WriteHeader(404)
			return
		}
		// /admin 的原始摘要含属主，且没有 ok/data 包装。
		out = map[string]any{"vm": r.vmJSON(true), "active": r.vm.Active}
	case path == "/users":
		out["data"] = map[string]any{"items": []map[string]any{{"id": "tenant", "role": "user", "enabled": true}}}
	case path == "/vms/create":
		r.createRequest = body
		if r.createFailStatus != 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(r.createFailStatus)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": map[string]any{"code": r.createFailCode, "message": "rejected"}})
			return
		}
		r.timezone, _ = body["timezone"].(string)
		if explicit, _ := body["proxy_id"].(string); explicit != "" && !r.poolEmpty && !r.deferAllocation {
			r.proxyID = explicit
		} else if body["auto_allocate_proxy"] == true && !r.poolEmpty && !r.deferAllocation {
			r.proxyID = "px-auto"
		}
		if n, ok := body["max_concurrency"].(float64); ok {
			r.vmConcurrency = int(n)
		}
		r.created++
		r.vm = &vm2apiVM{ID: body["id"].(string), Platform: body["platform"].(string), Status: "stopped", Kernel: "ubuntu-24.04"}
		require.Equal(t, false, body["start"])
		out["data"] = map[string]any{"vm": r.vmJSON(false)}
	case path == "/vms/slot/allocate-proxy":
		r.allocated++
		if r.poolEmpty {
			w.WriteHeader(http.StatusConflict)
			return
		}
		if !r.allocationMissing {
			r.proxyID = "px-recovered"
		}
		out["data"] = map[string]any{"proxy": map[string]any{"id": r.proxyID}}
	case path == "/proxies/px-configured/bind":
		require.Equal(t, "slot", body["vm_id"])
		if r.poolEmpty {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		r.proxyID = "px-configured"
		out["data"] = map[string]any{"proxy": map[string]any{"id": r.proxyID}}
	case path == "/vms/slot" && req.Method == http.MethodGet:
		if r.vm == nil {
			w.WriteHeader(404)
			return
		}
		health := map[string]any{"process_up": r.kernelUp, "reachable": r.kernelUp && !r.kernelNeverReady}
		kind := "rust_health"
		if r.vm.Platform == PlatformOpenAI {
			kind = "codex_health"
		}
		out["data"] = map[string]any{"vm": r.vmJSON(false), "kernel": map[string]any{kind: health}}
	case path == "/vms/slot/owner":
		r.vm.OwnerUserID = body["user_id"].(string)
		out["data"] = map[string]any{"vm": r.vm}
	case path == "/vms/import":
		require.Equal(t, "tenant", r.vm.OwnerUserID, "导入前必须先隔离属主")
		r.imported++
		r.lastImport = body
		r.importBodies = append(r.importBodies, body)
		exported := body["sub2api"].(map[string]any)
		require.Equal(t, r.expectAccess, exported["credentials"].(map[string]any)["access_token"])
		if r.importFailure == 0 || r.importApplies {
			r.vm.HasToken = true
			// vm2api 记录导入时带的过期时间（Codex 读顶层 expires_at，Claude 读导出里的凭据）。
			if ms, ok := body["expires_at"].(float64); ok {
				r.vmExpiresMs = int64(ms)
			}
		}
		switch {
		case r.importFailure < 0:
			conn, _, err := w.(http.Hijacker).Hijack()
			require.NoError(t, err)
			_ = conn.Close()
			return
		case r.importFailure > 0:
			w.WriteHeader(r.importFailure)
			return
		}
	case path == "/api-keys" && req.Method == http.MethodGet:
		keys := []vm2apiKey{}
		if r.key != nil {
			keys = append(keys, *r.key)
		}
		out["keys"] = keys
	case path == "/api-keys" && req.Method == http.MethodPost:
		r.plainKey = body["custom_key"].(string)
		r.key = &vm2apiKey{ID: "key-1", Name: body["name"].(string), Category: body["category"].(string), GroupType: body["group_type"].(string), UserID: body["user_id"].(string), AllowedVMs: []string{body["allowed_vms"].([]any)[0].(string)}, Status: "active"}
		if n, ok := body["max_concurrency"].(float64); ok {
			limit := int(n)
			r.key.MaxConcurrency = &limit
		}
		out["item"] = r.key
		if r.loseKeyReply {
			r.loseKeyReply = false
			w.WriteHeader(504)
			return
		}
	case path == "/api-keys/key-1/reveal":
		out["key"] = r.plainKey
	case path == "/api-keys/key-1" && req.Method == http.MethodPatch:
		if r.failKeyDisable && body["status"] == "disabled" {
			w.WriteHeader(500)
			return
		}
		if status, ok := body["status"].(string); ok && !r.patchIgnoresStatus {
			r.key.Status = status
		}
		if n, ok := body["max_concurrency"].(float64); ok {
			limit := int(n)
			r.key.MaxConcurrency = &limit
			r.keyConcurPatch++
		}
		out["item"] = r.key
	case path == "/api-keys/key-1" && req.Method == http.MethodDelete:
		if !r.deleteKeyIgnored {
			r.key = nil
		}
		out["deleted"] = "key-1"
	case path == "/vms/slot/start":
		r.started++
		r.vm.Status = "running"
		r.kernelUp = true
		if r.beforeStart != nil {
			r.beforeStart()
		}
	case path == "/vms/slot/schedulable":
		r.vm.Schedulable = body["schedulable"].(bool)
	case path == "/vms/slot" && req.Method == http.MethodPatch:
		r.vmPatches = append(r.vmPatches, body)
		if n, ok := body["max_concurrency"].(float64); ok {
			r.vmConcurrency = int(n)
		}
	case path == "/vms/slot/stop":
		r.stopped++
		r.vm.Status = "stopped"
		r.vm.Schedulable = false
		if !r.kernelStaysUpAfterStop {
			r.kernelUp = false
		}
		out["data"] = map[string]any{"halt": map[string]any{"ok": !r.invalidHalt, "action": "stopped"}}
	case path == "/vms/slot" && req.Method == http.MethodDelete:
		if r.deleteActiveConflict && r.vm.Active {
			w.WriteHeader(http.StatusConflict)
			return
		}
		r.deleted++
		r.vm = nil
	default:
		t.Errorf("unexpected request: %s %s", req.Method, path)
		w.WriteHeader(500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	require.NoError(t, json.NewEncoder(w).Encode(out))
}

func (r *vm2apiTestRemote) vmJSON(raw bool) map[string]any {
	out := map[string]any{"id": r.vm.ID, "platform": r.vm.Platform, "status": r.vm.Status, "kernel": r.vm.Kernel, "has_token": r.vm.HasToken, "schedulable": r.vm.Schedulable, "active": r.vm.Active}
	out["proxy_id"], out["timezone"] = r.proxyID, r.timezone
	out["proxy_configured"], out["can_import_credential"] = r.proxyID != "", r.proxyID != "" && !r.proxyUnavailable
	out["email"], out["org_uuid"], out["has_refresh"] = r.vmEmail, r.vmOrgUUID, r.vmHasRefresh
	if r.vmExpiresMs > 0 {
		out["expires_at"] = r.vmExpiresMs
	}
	if r.vmConcurrency > 0 {
		out["max_concurrency"] = r.vmConcurrency
	}
	if raw {
		out["owner_user_id"] = r.vm.OwnerUserID
	}
	return out
}

func vm2apiFixture(t *testing.T) (*VM2APIService, *vm2apiMemoryRepo, *vm2apiTestRemote, *VM2APIWork) {
	t.Helper()
	remote := &vm2apiTestRemote{expectAccess: "source-access"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { remote.serve(t, w, r) }))
	t.Cleanup(server.Close)
	repo := &vm2apiMemoryRepo{connection: &VM2APIConnection{ID: "conn", BaseURL: server.URL, TenantUserID: "tenant", RuntimeType: "docker", Enabled: true, ManagementKeyCiphertext: "cipher:master-test"}, binding: &VM2APIAccountBinding{AccountID: 1, ConnectionID: "conn", VMID: "slot", DesiredState: "ready", ObservedState: "pending", Generation: 1}, account: &Account{ID: 1, Name: "account", Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Concurrency: 2, Extra: map[string]any{"execution_mode": "vm2api", "vm2api_connection_id": "conn"}, Credentials: map[string]any{"access_token": "source-access", "refresh_token": "source-refresh", "chatgpt_account_id": "stable-id"}}}
	b := *repo.binding
	work := &VM2APIWork{Binding: &b, Lease: VM2APILease{AccountID: 1, Generation: 1, WorkerID: "worker"}}
	s := NewVM2APIService(repo, vm2apiTestEncryptor{})
	// 远端是本地 httptest，生命周期测试一次会发几十个管理请求，不需要真实限速。
	s.managementGate.burst, s.managementGate.refillPerSec = 1e6, 1e6
	return s, repo, remote, work
}

func TestVM2APIProvisionLifecycle(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	ctx := context.Background()
	require.NoError(t, s.processWork(ctx, work))
	require.True(t, repo.completed)
	require.Equal(t, 1, remote.created)
	require.Equal(t, 1, remote.imported)
	require.Empty(t, repo.binding.HandoffCiphertext)
	require.NotContains(t, repo.account.Credentials, "access_token")
	require.Equal(t, "stable-id", repo.account.Credentials["chatgpt_account_id"])
	resolved, err := s.ResolveAccount(ctx, repo.account)
	require.NoError(t, err)
	require.Equal(t, remote.plainKey, resolved.APIKey)
	require.NotEqual(t, "source-access", resolved.APIKey)
	require.NoError(t, s.processWork(ctx, work))
	require.Equal(t, 1, remote.created)
	require.Equal(t, 1, remote.imported)
	repo.account.Status = StatusDisabled
	repo.binding.DesiredState = "stopped"
	work.Binding.DesiredState = "stopped"
	require.NoError(t, s.processWork(ctx, work))
	require.Equal(t, "disabled", remote.key.Status)
	require.Equal(t, "stopped", remote.vm.Status)
	_, err = s.ResolveAccount(ctx, repo.account)
	require.ErrorIs(t, err, ErrVM2APINotReady)
	repo.deleted = true
	repo.binding.DesiredState = "deleted"
	work.Binding.DesiredState = "deleted"
	require.NoError(t, s.processWork(ctx, work))
	require.Nil(t, remote.key)
	require.Nil(t, remote.vm)
	require.Equal(t, 1, remote.deleted)
	require.Empty(t, repo.binding.KeyCiphertext)
	require.NoError(t, s.processWork(ctx, work))
	require.Equal(t, 1, remote.deleted)
}

func TestVM2APIKeyCreationTimeoutRecoversSameSecret(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	remote.loseKeyReply = true
	require.Error(t, s.processWork(context.Background(), work))
	require.NotEmpty(t, repo.binding.KeyCiphertext)
	require.Empty(t, repo.binding.KeyID)
	key := remote.plainKey
	require.NoError(t, s.processWork(context.Background(), work))
	require.Equal(t, key, remote.plainKey)
	require.Equal(t, "key-1", repo.binding.KeyID)
	require.Equal(t, 1, remote.created)
}

func TestVM2APIStaleWorkerCannotPublishReady(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	remote.beforeStart = func() {
		repo.account.Status = StatusDisabled
		repo.binding.Generation++
		repo.binding.DesiredState = "stopped"
	}
	require.ErrorIs(t, s.processWork(context.Background(), work), ErrVM2APIChanged)
	require.False(t, repo.completed)
}

func TestVM2APIStoppingRecoversKeyAfterCreateTimeout(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	remote.loseKeyReply = true
	require.Error(t, s.processWork(context.Background(), work))
	repo.account.Status = StatusDisabled
	repo.binding.DesiredState = "stopped"
	work.Binding.DesiredState = "stopped"
	require.NoError(t, s.processWork(context.Background(), work))
	require.Equal(t, "disabled", remote.key.Status)
	require.Equal(t, "key-1", repo.binding.KeyID)
}

func TestVM2APIStopsVMEvenWhenKeyDisableFails(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	require.NoError(t, s.processWork(context.Background(), work))
	remote.failKeyDisable = true
	repo.account.Status = StatusDisabled
	repo.binding.DesiredState = "stopped"
	work.Binding.DesiredState = "stopped"
	require.Error(t, s.processWork(context.Background(), work))
	require.Equal(t, "stopped", remote.vm.Status)
}

func TestVM2APIRejectsCrossOwnerSlotAndBroadKey(t *testing.T) {
	for _, test := range []string{"owner", "key"} {
		t.Run(test, func(t *testing.T) {
			s, _, remote, work := vm2apiFixture(t)
			if test == "owner" {
				remote.vm = &vm2apiVM{ID: "slot", Platform: PlatformOpenAI, OwnerUserID: "other", HasToken: true}
			}
			if test == "key" {
				remote.key = &vm2apiKey{ID: "other", Name: "Sub2API slot", Category: "oauth", GroupType: "all", UserID: "tenant"}
			}
			require.Error(t, s.processWork(context.Background(), work))
			require.Zero(t, remote.started)
		})
	}
}

func TestVM2APIExclusiveSharingDisabledStillRuns(t *testing.T) {
	_, repo, _, _ := vm2apiFixture(t)
	repo.account.Extra[SharedPoolOwnerKey] = int64(9)
	repo.account.Extra[SharedPoolEnabledKey] = false
	repo.account.Extra[ExclusiveModeKey] = true
	repo.account.Extra[ExclusiveActiveKey] = true
	repo.account.Extra[ExclusiveExpiresAtKey] = time.Now().Add(time.Hour).Format(time.RFC3339Nano)
	require.Equal(t, "ready", VM2APIDesiredState(&VM2APIAccountState{Account: repo.account}))
	repo.account.Extra[SharedPoolAdminDisabledKey] = true
	require.Equal(t, "stopped", VM2APIDesiredState(&VM2APIAccountState{Account: repo.account}))
}

func TestVM2APIDesiredStateHonorsAccountExpiry(t *testing.T) {
	expired := time.Now().Add(-time.Minute)
	future := time.Now().Add(time.Hour)
	account := &Account{Status: StatusActive, Schedulable: true, AutoPauseOnExpired: true, ExpiresAt: &expired,
		Extra: map[string]any{AccountExecutionModeExtraKey: AccountExecutionModeVM2API}}

	require.Equal(t, "stopped", VM2APIDesiredState(&VM2APIAccountState{Account: account}))
	account.ExpiresAt = &future
	require.Equal(t, "ready", VM2APIDesiredState(&VM2APIAccountState{Account: account}))
	account.ExpiresAt = &expired
	account.AutoPauseOnExpired = false
	require.Equal(t, "ready", VM2APIDesiredState(&VM2APIAccountState{Account: account}))
}
