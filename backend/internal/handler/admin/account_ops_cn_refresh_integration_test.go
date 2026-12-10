//go:build integration

package admin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type cnRefreshPGTransport struct {
	client *http.Client
	target *url.URL
	calls  atomic.Int32
}

func (u *cnRefreshPGTransport) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	if req.URL.Hostname() != "api.deepseek.com" && req.URL.Hostname() != "api.moonshot.cn" {
		return nil, fmt.Errorf("unexpected fixture destination")
	}
	u.calls.Add(1)
	cloned := req.Clone(req.Context())
	target := *req.URL
	target.Scheme, target.Host = u.target.Scheme, u.target.Host
	cloned.URL, cloned.Host = &target, req.URL.Host
	return u.client.Do(cloned)
}
func (u *cnRefreshPGTransport) DoWithTLS(req *http.Request, p string, id int64, n int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, p, id, n)
}

func TestRanxiA3CNRefreshHTTPPersistsThenRereadsGuardedBalance(t *testing.T) {
	client, db := accountChainPG(t)
	ctx := t.Context()
	var status atomic.Int32
	status.Store(200)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer fixture-cn-key", r.Header.Get("Authorization"))
		w.WriteHeader(int(status.Load()))
		if status.Load() != 200 {
			_, _ = w.Write([]byte(`{"error":"private provider fixture failure"}`))
			return
		}
		if r.Host == "api.moonshot.cn" {
			require.Equal(t, "/v1/users/me/balance", r.URL.Path)
			_, _ = w.Write([]byte(`{"code":0,"data":{"available_balance":0}}`))
		} else {
			require.Equal(t, "/user/balance", r.URL.Path)
			_, _ = w.Write([]byte(`{"is_available":true,"balance_infos":[{"currency":"USD","total_balance":"0"},{"currency":"CNY","total_balance":"99"}]}`))
		}
	}))
	defer provider.Close()
	target, err := url.Parse(provider.URL)
	require.NoError(t, err)
	upstream := &cnRefreshPGTransport{client: provider.Client(), target: target}
	accounts := repository.NewAccountRepository(client, db, nil)
	probe := service.NewUpstreamBillingProbeService(accounts, nil, nil)
	probe.SetCNBalanceService(service.NewCNProviderBalanceService(accounts, nil, upstream, nil))
	ops := service.NewAccountOpsService(repository.NewSettingRepository(client), repository.NewAccountOpsRepository(db), nil)
	ops.SetNotificationDependencies(accounts, nil, false, "UTC")
	h := NewAccountHandler(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	h.SetUpstreamBillingProbeService(probe)
	r := gin.New()
	r.POST("/account-ops/accounts/:id/balance/refresh", h.RefreshAccountOpsBalance)
	r.GET("/account-ops/threshold-accounts", NewAccountOpsHandler(ops, nil).ThresholdAccounts)
	for _, platform := range []string{service.PlatformDeepseek, service.PlatformKimi} {
		t.Run(platform, func(t *testing.T) {
			base, unit := service.DefaultDeepseekBaseURL, "USD"
			if platform == service.PlatformKimi {
				base, unit = service.DefaultKimiPayGBaseURL, "CNY"
			}
			entity, err := client.Account.Create().SetName("cn-refresh-" + uuid.NewString()).SetPlatform(platform).SetType("apikey").
				SetCredentials(map[string]any{"api_key": "fixture-cn-key", "account_mode": "payg", "base_url": base}).
				SetExtra(map[string]any{service.UpstreamBillingProbeEnabledExtraKey: false, service.UpstreamBillingRateSyncEnabledExtraKey: true, service.UpstreamBillingGroupSyncEnabledExtraKey: true}).Save(ctx)
			require.NoError(t, err)
			path := fmt.Sprintf("/account-ops/accounts/%d/balance/refresh", entity.ID)
			refresh := func(want string) {
				t.Helper()
				w := accountUsageChainCall(r, "POST", path, `{"base_url":"https://untrusted.invalid","api_key":"ignored"}`)
				require.Equal(t, 200, w.Code, w.Body.String())
				require.Contains(t, w.Body.String(), `"balance_status":"`+want+`"`)
				require.NotContains(t, w.Body.String(), "private provider")
				require.NotContains(t, w.Body.String(), "fixture-cn-key")
			}
			read := func() service.AccountOpsBalanceAccount {
				t.Helper()
				before := upstream.calls.Load()
				w := accountUsageChainCall(r, "GET", "/account-ops/threshold-accounts", "")
				require.Equal(t, 200, w.Code, w.Body.String())
				var response struct {
					Data struct {
						Items []service.AccountOpsBalanceAccount
					}
				}
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
				require.Equal(t, before, upstream.calls.Load(), "只读列表不能触发供应商探测")
				for _, item := range response.Data.Items {
					if item.AccountID == entity.ID {
						return item
					}
				}
				t.Fatal("CN threshold row missing")
				return service.AccountOpsBalanceAccount{}
			}
			require.Equal(t, "unknown", read().BalanceStatus)
			status.Store(200)
			refresh("ok")
			item := read()
			require.Equal(t, "ok", item.BalanceStatus)
			require.Equal(t, unit, item.Unit)
			require.Zero(t, *item.Balance)
			require.False(t, item.ProbeEnabled)
			oldEditor, err := accounts.GetByID(ctx, entity.ID)
			require.NoError(t, err)
			require.Equal(t, true, oldEditor.Extra[service.UpstreamBillingRateSyncEnabledExtraKey])
			require.Equal(t, true, oldEditor.Extra[service.UpstreamBillingGroupSyncEnabledExtraKey])
			status.Store(503)
			refresh("failed")
			oldEditor.Name = "older-editor-rename"
			require.NoError(t, accounts.Update(ctx, oldEditor))
			require.Equal(t, "failed", read().BalanceStatus)
			require.Nil(t, read().Balance)
			status.Store(200)
			refresh("ok")
			saved, err := accounts.GetByID(ctx, entity.ID)
			require.NoError(t, err)
			observation := saved.Extra[platform+"_balance_observation"].(map[string]any)
			observation["observed_at"], observation["fresh_until"] = time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
			require.NoError(t, accounts.UpdateExtra(ctx, entity.ID, map[string]any{platform + "_balance_observation": observation}))
			item = read()
			require.Equal(t, "stale", item.BalanceStatus)
			require.Nil(t, item.Balance)
			require.Zero(t, *item.LastKnownBalance)
			now, until := time.Now().UTC(), time.Now().UTC().Add(time.Hour)
			channel := &service.UpstreamBillingProbeSnapshot{Status: "ok", Balance: &service.UpstreamBalanceSnapshot{Status: "ok", ReceivedAt: &now, FreshUntil: &until, Data: map[string]any{"remaining": 17.0, "unit": "USD"}}}
			require.NoError(t, accounts.UpdateExtra(ctx, entity.ID, map[string]any{service.UpstreamBillingProbeExtraKey: channel}))
			refresh("ok")
			item = read()
			require.Equal(t, "USD", item.Unit)
			require.Equal(t, 17.0, *item.Balance, "fresh渠道金额优先于CN当前零值")
			saved, err = accounts.GetByID(ctx, entity.ID)
			require.NoError(t, err)
			saved.Credentials["api_key"] = "rotated-fixture"
			require.NoError(t, accounts.Update(ctx, saved))
			require.NoError(t, accounts.UpdateExtra(ctx, entity.ID, map[string]any{service.UpstreamBillingProbeExtraKey: nil}))
			require.Equal(t, "unknown", read().BalanceStatus)
			require.Nil(t, read().Balance)
		})
	}
}
