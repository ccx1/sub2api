package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type cpsQuotaRemote struct {
	enabled, unsupported     bool
	wrongID, wrongProvider   bool
	quotaStatus, resetStatus int
	members                  int
	calls                    map[string]int
	resetIDs                 []string
	quota                    map[string]any
	onQuota                  func()
}

func cpsQuotaFixture(t *testing.T) (*VM2APIService, *Account, *cpsQuotaRemote) {
	t.Helper()
	remote := &cpsQuotaRemote{enabled: true, members: 1, calls: map[string]int{}, quota: map[string]any{
		"limitReached": false, "refreshedAtDisplay": "刚刚",
		"windows": []any{
			map[string]any{"key": "codex:18000s", "limitId": "codex", "windowSeconds": 18000, "usedPercent": 25.0, "role": "secondary", "resetAtDisplay": "2026-12-02 12:00:00"},
			map[string]any{"key": "codex:604800s", "limitId": "codex", "windowSeconds": 604800, "usedPercent": 50.0, "role": "primary", "resetAtDisplay": "2026-12-08 12:00:00"},
		},
		"credits": map[string]any{"hasCredits": true, "unlimited": false, "balance": "0.0123456789012345"},
	}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { remote.serve(t, w, r) }))
	t.Cleanup(server.Close)
	account := &Account{ID: 7, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
		Extra: map[string]any{AccountExecutionModeExtraKey: AccountExecutionModeVM2API, VM2APIConnectionIDExtraKey: "cps-conn"}}
	repo := &vm2apiMemoryRepo{account: account,
		connection: &VM2APIConnection{ID: "cps-conn", Provider: ExternalHostingProviderCPS, BaseURL: server.URL,
			Enabled: true, ManagementKeyCiphertext: "cipher:cps-management-fixture"},
		binding: &VM2APIAccountBinding{AccountID: 7, ConnectionID: "cps-conn", VMID: "stable", KeyID: "key-id", KeyCiphertext: "cipher:cps-runtime-fixture",
			DesiredState: "ready", ObservedState: "ready", Generation: 2, ProviderState: map[string]string{
				"remote_account_id": "remote-id", "remote_group_id": "group-id", "owner_token": "owner-token",
				"expected_user_id": "user-id", "expected_account_id": "workspace-id",
			}},
	}
	return NewVM2APIService(repo, vm2apiTestEncryptor{}), account, remote
}

func (remote *cpsQuotaRemote) account() map[string]any {
	return map[string]any{"id": "remote-id", "name": "Sub2API CPS stable", "provider": "openai", "authenticationKind": "oauth",
		"email": "fixture@example.com", "userId": "user-id", "accountId": "workspace-id", "planType": "plus", "enabled": remote.enabled,
		"groups": []any{map[string]any{"id": "group-id", "enabled": true}}, "quota": remote.quota,
		"capabilities": map[string]any{"quota": !remote.unsupported, "quotaRefresh": !remote.unsupported,
			"resetCredits": !remote.unsupported, "consumeResetCredit": !remote.unsupported}}
}

func (remote *cpsQuotaRemote) serve(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	require.Equal(t, "cps-management-fixture", r.Header.Get("x-api-key"))
	require.Empty(t, r.Header.Get("Authorization"), "管理请求不使用本地 OAuth")
	remote.calls[r.Method+" "+r.URL.Path]++
	w.Header().Set("Content-Type", "application/json")
	var data any
	switch r.URL.Path {
	case "/api/admin/account-groups":
		data = map[string]any{"items": []any{map[string]any{"id": "group-id", "name": "Sub2API CPS stable", "description": "sub2api:owner-token", "enabled": true}}, "page": map[string]any{"total": 1}}
	case "/api/admin/accounts":
		require.Equal(t, "group-id", r.URL.Query().Get("groupId"))
		items := []any{}
		for range remote.members {
			items = append(items, remote.account())
		}
		data = map[string]any{"items": items, "page": map[string]any{"total": len(items)}}
	case "/api/admin/accounts/detail":
		require.Equal(t, "remote-id", r.URL.Query().Get("accountId"))
		data = map[string]any{"account": remote.account()}
	case "/api/admin/client-keys":
		data = map[string]any{"items": []any{map[string]any{"id": "key-id", "name": "Sub2API CPS stable", "routingScope": "groups",
			"enabled": remote.enabled, "groups": []any{map[string]any{"id": "group-id", "enabled": true}}}}, "total": 1}
	case "/api/admin/client-keys/reveal":
		require.Equal(t, "key-id", r.URL.Query().Get("id"))
		data = map[string]any{"id": "key-id", "plaintextKey": "cps-runtime-fixture"}
	case "/api/admin/accounts/quota", "/api/admin/accounts/quota/refresh":
		remote.serveQuota(t, w, r)
		return
	case "/api/admin/accounts/reset-credits":
		remote.serveReset(t, w, r)
		return
	default:
		t.Errorf("unexpected outbound request: %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotImplemented)
		return
	}
	cpsQuotaWrite(w, data)
}

func (remote *cpsQuotaRemote) serveQuota(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	if r.Method == http.MethodPost {
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Equal(t, map[string]any{"accountId": "remote-id"}, body)
	} else {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "remote-id", r.URL.Query().Get("accountId"))
	}
	if remote.quotaStatus != 0 {
		w.WriteHeader(remote.quotaStatus)
		_, _ = w.Write([]byte(`{"message":"private-upstream-error"}`))
		return
	}
	account := remote.account()
	if remote.wrongID {
		account["id"] = "foreign-account"
	}
	if remote.wrongProvider {
		account["provider"] = "xai"
	}
	if remote.onQuota != nil {
		remote.onQuota()
	}
	cpsQuotaWrite(w, map[string]any{"account": account})
}

func (remote *cpsQuotaRemote) serveReset(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	if remote.resetStatus != 0 {
		w.WriteHeader(remote.resetStatus)
		return
	}
	if r.Method == http.MethodGet {
		require.Equal(t, "remote-id", r.URL.Query().Get("accountId"))
		cpsQuotaWrite(w, map[string]any{"availableCount": 2, "credits": []any{map[string]any{"id": "credit-id", "expiresAt": "2026-12-20T00:00:00Z"}}})
		return
	}
	var body map[string]string
	require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
	require.Equal(t, "remote-id", body["accountId"])
	require.Len(t, body, 2)
	operation, err := uuid.Parse(body["redeemRequestId"])
	require.NoError(t, err)
	require.Equal(t, uuid.Version(4), operation.Version())
	remote.resetIDs = append(remote.resetIDs, body["redeemRequestId"])
	cpsQuotaWrite(w, map[string]any{"code": "reset", "credit": map[string]any{"id": "credit-id", "resetType": "codex_rate_limits"}})
}

func cpsQuotaWrite(w http.ResponseWriter, data any) {
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": data})
}
