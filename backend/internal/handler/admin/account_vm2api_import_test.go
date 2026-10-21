package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// VM 托管账号的出口由 vm2api 连接分配：导出文件里附带的本地代理不解析、找不到也不算失败；
// 本地账号的行为保持不变。
func TestImportDataVMAccountIgnoresSourceProxy(t *testing.T) {
	router, adminSvc := setupAccountDataRouter()
	payload := map[string]any{
		"data": map[string]any{
			"type":    dataType,
			"version": dataVersion,
			"proxies": []map[string]any{},
			"accounts": []map[string]any{
				{
					"name": "vm", "platform": service.PlatformOpenAI, "type": service.AccountTypeOAuth,
					"credentials": map[string]any{"access_token": "x", "refresh_token": "y"},
					"extra":       map[string]any{"execution_mode": "vm2api", "vm2api_connection_id": "conn"},
					"proxy_key":   "socks5|9.9.9.9|1080||", "concurrency": 3, "priority": 50,
				},
				{
					"name": "local", "platform": service.PlatformOpenAI, "type": service.AccountTypeOAuth,
					"credentials": map[string]any{"access_token": "x"},
					"proxy_key":   "socks5|9.9.9.9|1080||", "concurrency": 3, "priority": 50,
				},
			},
		},
		"skip_default_group_bind": true,
	}
	body, _ := json.Marshal(payload)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/data", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	require.Len(t, adminSvc.createdAccounts, 1, "本地账号找不到代理仍按原规则失败")
	created := adminSvc.createdAccounts[0]
	require.Equal(t, "vm", created.Name)
	require.Nil(t, created.ProxyID)
	require.True(t, created.VM2APIIgnoreLocalProxy)
	require.Contains(t, rec.Body.String(), "proxy_key not found")
}

// 交接完成前（本地仍有令牌）再导入同一个 accessToken：不能把 VM 账号的凭据改成只有 AT 的版本。
func TestImportCodexSessionsAccessTokenOnlyKeepsVMCredentials(t *testing.T) {
	token := buildCodexAccessToken(t, "workspace-1", "user-1", time.Now().Add(time.Hour))
	svc := newCodexImportMemoryAdminService([]service.Account{{
		ID:       31,
		Name:     "vm",
		Platform: service.PlatformOpenAI,
		Type:     service.AccountTypeOAuth,
		Credentials: map[string]any{
			"chatgpt_account_id": "workspace-1",
			"chatgpt_user_id":    "user-1",
			"access_token":       token,
			"refresh_token":      "refresh-handed-to-vm",
		},
		Extra: map[string]any{"execution_mode": "vm2api", "vm2api_connection_id": "conn"},
	}})
	handler := NewAccountHandler(svc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	result, err := handler.importCodexSessions(context.Background(), CodexSessionImportRequest{SkipDefaultGroupBind: boolPtr(true)},
		[]codexImportEntry{{Index: 1, Value: map[string]any{"access_token": token}}})
	require.NoError(t, err)
	require.Equal(t, 1, result.Updated)
	require.Len(t, svc.updatedAccounts, 1)
	update := svc.updatedAccounts[0].input
	require.Nil(t, update.Credentials, "VM 托管账号的凭据由 VM 维护")
	require.Nil(t, update.ExpiresAt)
	require.Nil(t, update.AutoPauseOnExpired)
	var warned bool
	for _, warning := range result.Warnings {
		if strings.Contains(warning.Message, "VM 托管") {
			warned = true
		}
	}
	require.True(t, warned, "%+v", result.Warnings)
}

// 导入默认交给 VM 时，Codex 会话导入新建的账号同样丢弃批量设置里的本地代理。
func TestImportCodexSessionsCreateAllowsVMToDropLocalProxy(t *testing.T) {
	svc := newCodexImportMemoryAdminService(nil)
	handler := NewAccountHandler(svc, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	proxyID := int64(5)
	_, err := handler.importCodexSessions(context.Background(), CodexSessionImportRequest{SkipDefaultGroupBind: boolPtr(true), ProxyID: &proxyID},
		[]codexImportEntry{{Index: 1, Value: buildCodexRefreshImportValue(t, "workspace-9", "user-9", "refresh-9")}})
	require.NoError(t, err)
	require.Len(t, svc.createdAccounts, 1)
	require.True(t, svc.createdAccounts[0].VM2APIIgnoreLocalProxy)
}
