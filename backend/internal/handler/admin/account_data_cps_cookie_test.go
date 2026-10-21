package admin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestExportDataExcludesCPSCookieRuntimeState(t *testing.T) {
	router, admin := setupAccountDataRouter()
	extra := map[string]any{service.OpenAICPSCookieStateExtraKey: map[string]any{"cookies": []any{"cps-private-secret"}}, service.OpenAICPSEnabledExtraKey: true, "ordinary": "keep"}
	admin.accounts = []service.Account{{ID: 21, Name: "account", Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Credentials: map[string]any{"access_token": "backup-token"}, Extra: extra}}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/admin/accounts/data?include_proxies=false", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.NotContains(t, recorder.Body.String(), "cps-private-secret")
	require.NotContains(t, recorder.Body.String(), service.OpenAICPSCookieStateExtraKey)
	require.Contains(t, recorder.Body.String(), service.OpenAICPSEnabledExtraKey)
	require.Contains(t, extra, service.OpenAICPSCookieStateExtraKey)
}

func TestImportDataDropsCPSCookieRuntimeState(t *testing.T) {
	router, admin := setupAccountDataRouter()
	account := importEditDataAccount("imported")
	account.Extra = map[string]any{service.OpenAICPSCookieStateExtraKey: map[string]any{"cookies": []any{"source-cookie"}}, service.OpenAICPSEnabledExtraKey: true}
	body, err := json.Marshal(DataImportRequest{Data: DataPayload{Accounts: []DataAccount{account}, Proxies: []DataProxy{}}})
	require.NoError(t, err)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/data", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Len(t, admin.createdAccounts, 1)
	require.NotContains(t, admin.createdAccounts[0].Extra, service.OpenAICPSCookieStateExtraKey)
	require.Equal(t, true, admin.createdAccounts[0].Extra[service.OpenAICPSEnabledExtraKey])
}
