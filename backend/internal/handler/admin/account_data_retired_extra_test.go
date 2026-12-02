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

func TestExportDataExcludesRetiredModeExtra(t *testing.T) {
	router, admin := setupAccountDataRouter()
	extra := map[string]any{"openai_cps_cookie_state": map[string]any{"cookies": []any{"retired-private-secret"}}, "openai_cps_enabled": true, "ordinary": "keep"}
	admin.accounts = []service.Account{{ID: 21, Name: "account", Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Credentials: map[string]any{"access_token": "backup-token"}, Extra: extra}}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/admin/accounts/data?include_proxies=false", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.NotContains(t, recorder.Body.String(), "retired-private-secret")
	require.NotContains(t, recorder.Body.String(), "openai_cps_")
	require.Contains(t, recorder.Body.String(), "ordinary")
	require.Contains(t, extra, "openai_cps_cookie_state")
}

func TestImportDataDropsRetiredModeExtra(t *testing.T) {
	router, admin := setupAccountDataRouter()
	account := importEditDataAccount("imported")
	account.Extra = map[string]any{"openai_cps_cookie_state": map[string]any{"cookies": []any{"source-cookie"}}, "openai_cps_enabled": true, "ordinary": "keep"}
	body, err := json.Marshal(DataImportRequest{Data: DataPayload{Accounts: []DataAccount{account}, Proxies: []DataProxy{}}})
	require.NoError(t, err)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/data", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Len(t, admin.createdAccounts, 1)
	require.NotContains(t, admin.createdAccounts[0].Extra, "openai_cps_cookie_state")
	require.NotContains(t, admin.createdAccounts[0].Extra, "openai_cps_enabled")
	require.Equal(t, "keep", admin.createdAccounts[0].Extra["ordinary"])
}
