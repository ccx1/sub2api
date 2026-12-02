package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type manualAPIKeyAccounts struct {
	service.AdminAccountRepository
	created []*service.Account
}

func (r *manualAPIKeyAccounts) Create(_ context.Context, account *service.Account) error {
	account.ID = int64(len(r.created) + 1)
	r.created = append(r.created, account)
	return nil
}

type manualAPIKeyGroups struct{ service.AdminGroupRepository }

func (manualAPIKeyGroups) ListActiveByPlatform(context.Context, string) ([]service.Group, error) {
	return []service.Group{}, nil
}

type manualAPIKeySettings struct {
	service.SettingRepository
	raw   string
	err   error
	reads int
}

func (r *manualAPIKeySettings) GetValue(_ context.Context, key string) (string, error) {
	if key == service.SettingKeyAccountImportSettings {
		r.reads++
		return r.raw, r.err
	}
	if key == service.SettingKeyAccountProtectionDefaultMode {
		return string(service.AntiDegradeModeMinimal), nil
	}
	return "", service.ErrSettingNotFound
}

type manualAPIKeyProxies struct{ service.ProxyRepository }

func (manualAPIKeyProxies) GetByID(_ context.Context, id int64) (*service.Proxy, error) {
	return &service.Proxy{ID: id, Name: "fixture", Protocol: "http", Host: "127.0.0.1", Port: 1, Status: service.StatusActive}, nil
}

func (manualAPIKeyProxies) ListWithFilters(context.Context, pagination.PaginationParams, string, string, string) ([]service.Proxy, *pagination.PaginationResult, error) {
	return []service.Proxy{}, &pagination.PaginationResult{}, nil
}

func serveManualAPIKey(t *testing.T, path string, payload map[string]any, settings *manualAPIKeySettings) (*manualAPIKeyAccounts, *httptest.ResponseRecorder) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	accounts, proxies := &manualAPIKeyAccounts{}, manualAPIKeyProxies{}
	settingService := service.NewSettingService(settings, &config.Config{})
	settingService.SetProxyRepository(proxies)
	admin := service.NewAdminService(&config.Config{}, nil, manualAPIKeyGroups{}, accounts, proxies,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, settingService,
		nil, nil, nil, nil, nil, nil, nil, nil, nil)
	h := &AccountHandler{adminService: admin}
	router := gin.New()
	router.POST("/create", h.Create)
	router.POST("/batch", h.BatchCreate)
	router.POST("/data", h.ImportData)
	body, err := json.Marshal(payload)
	require.NoError(t, err)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/"+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	return accounts, rec
}

func manualAPIKeyPayload() map[string]any {
	return map[string]any{"name": "manual-fixture", "platform": service.PlatformOpenAI, "type": service.AccountTypeAPIKey,
		"credentials": map[string]any{"api_key": "fixture-only", "base_url": "https://example.invalid"}, "concurrency": 1}
}

func manualAPIKeyDefaults(t *testing.T, mode string) *manualAPIKeySettings {
	t.Helper()
	settings := service.DefaultAccountImportSettings()
	settings.Enabled, settings.ProxyMode, settings.ProtectionEnabled, settings.CodexTicketEnabled = true, mode, false, false
	if mode == "fixed" {
		settings.ProxyID = new(int64(7))
	} else {
		settings.Extra = map[string]any{service.RandomProxyPoolScopeExtraKey: "all", service.RandomProxyEmptyPoolPolicyExtraKey: "reject"}
	}
	raw, err := json.Marshal(settings)
	require.NoError(t, err)
	return &manualAPIKeySettings{raw: string(raw)}
}

func assertManualAPIKeyCreated(t *testing.T, accounts *manualAPIKeyAccounts, rec *httptest.ResponseRecorder, proxyID *int64, random bool) {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var result struct {
		Code int         `json:"code"`
		Data dto.Account `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	require.Zero(t, result.Code, rec.Body.String())
	require.Len(t, accounts.created, 1)
	created := accounts.created[0]
	require.Equal(t, proxyID, created.ProxyID)
	require.Equal(t, random, created.IsRandomProxy())
	require.Equal(t, proxyID, result.Data.ProxyID)
	require.Equal(t, random, (&service.Account{Extra: result.Data.Extra}).IsRandomProxy())
	require.Equal(t, created.ID, result.Data.ID)
}

func TestManualAPIKeyCreateSkipsImportProxyDefaultsUnlessOptedIn(t *testing.T) {
	for _, mode := range []string{"fixed", "random"} {
		for _, proxyValue := range []string{"omitted", "null", "zero"} {
			t.Run(mode+"/"+proxyValue, func(t *testing.T) {
				settings, payload := manualAPIKeyDefaults(t, mode), manualAPIKeyPayload()
				switch proxyValue {
				case "null":
					payload["proxy_id"] = nil
				case "zero":
					payload["proxy_id"] = 0
				}
				accounts, rec := serveManualAPIKey(t, "create", payload, settings)
				assertManualAPIKeyCreated(t, accounts, rec, nil, false)
				require.Zero(t, settings.reads, "手工创建不能依赖导入默认配置")
			})
		}
		for _, enabled := range []bool{false, true} {
			t.Run(mode+"/explicit_"+map[bool]string{false: "off", true: "on"}[enabled], func(t *testing.T) {
				settings, payload := manualAPIKeyDefaults(t, mode), manualAPIKeyPayload()
				payload["use_import_defaults"] = enabled
				accounts, rec := serveManualAPIKey(t, "create", payload, settings)
				var proxyID *int64
				if enabled && mode == "fixed" {
					proxyID = new(int64(7))
				}
				assertManualAPIKeyCreated(t, accounts, rec, proxyID, enabled && mode == "random")
				require.Equal(t, enabled, settings.reads > 0)
			})
		}
	}
}

func TestManualAPIKeyCreatePreservesExplicitProxyChoices(t *testing.T) {
	for _, defaults := range []string{"fixed", "random"} {
		for _, manual := range []string{"fixed", "random"} {
			t.Run(defaults+"/"+manual, func(t *testing.T) {
				payload := manualAPIKeyPayload()
				var proxyID *int64
				if manual == "fixed" {
					payload["proxy_id"], proxyID = 19, new(int64(19))
				} else {
					payload["extra"] = map[string]any{service.ProxyModeExtraKey: service.ProxyModeRandom,
						service.RandomProxyPoolScopeExtraKey: "all", service.RandomProxyEmptyPoolPolicyExtraKey: "direct"}
				}
				accounts, rec := serveManualAPIKey(t, "create", payload, manualAPIKeyDefaults(t, defaults))
				assertManualAPIKeyCreated(t, accounts, rec, proxyID, manual == "random")
				if manual == "random" {
					require.Equal(t, "direct", accounts.created[0].Extra[service.RandomProxyEmptyPoolPolicyExtraKey])
				}
			})
		}
	}
}

func TestManualAPIKeyCreateIgnoresBrokenImportSettings(t *testing.T) {
	for _, settings := range []*manualAPIKeySettings{{raw: `{"proxy_mode":"invalid"}`}, {err: errors.New("fixture settings unavailable")}} {
		accounts, rec := serveManualAPIKey(t, "create", manualAPIKeyPayload(), settings)
		assertManualAPIKeyCreated(t, accounts, rec, nil, false)
		require.Zero(t, settings.reads)
	}
}

func TestManualAPIKeyJSONImportStillInheritsDefaults(t *testing.T) {
	for _, path := range []string{"batch", "data"} {
		for _, mode := range []string{"fixed", "random"} {
			t.Run(path+"/"+mode, func(t *testing.T) {
				settings := manualAPIKeyDefaults(t, mode)
				payload := map[string]any{"accounts": []any{manualAPIKeyPayload()}}
				if path == "data" {
					payload = map[string]any{"data": map[string]any{"accounts": payload["accounts"], "proxies": []any{}}}
				}
				accounts, rec := serveManualAPIKey(t, path, payload, settings)
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				var result struct {
					Code int `json:"code"`
					Data struct {
						Success, Failed int
						AccountCreated  int `json:"account_created"`
						AccountFailed   int `json:"account_failed"`
					} `json:"data"`
				}
				require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
				require.Zero(t, result.Code)
				require.Zero(t, result.Data.Failed+result.Data.AccountFailed, rec.Body.String())
				require.Equal(t, 1, result.Data.Success+result.Data.AccountCreated, rec.Body.String())
				require.Len(t, accounts.created, 1)
				if mode == "fixed" {
					require.Equal(t, new(int64(7)), accounts.created[0].ProxyID)
				} else {
					require.True(t, accounts.created[0].IsRandomProxy())
				}
				require.Positive(t, settings.reads)
			})
		}
	}
}
