package admin

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAccountImportSettingsVM2APIRoundTripAndConflict(t *testing.T) {
	repo := &accountImportSettingsStore{}
	h := &SettingHandler{settingService: service.NewSettingService(repo, &config.Config{})}
	valid := `{"enabled":true,"protection_enabled":false,"codex_ticket_enabled":false,"proxy_mode":"preserve","execution_mode":"vm2api","vm2api_connection_id":"primary","extra":{}}`
	rec := serveImportSettings(t, h, http.MethodPut, valid)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = serveImportSettings(t, h, http.MethodGet, "")
	var result struct {
		Data service.AccountImportSettings `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	require.Equal(t, service.AccountExecutionModeVM2API, result.Data.ExecutionMode)
	require.Equal(t, "primary", result.Data.VM2APIConnectionID)
	for _, invalid := range []string{
		`{"enabled":true,"protection_enabled":false,"codex_ticket_enabled":true,"proxy_mode":"preserve","execution_mode":"vm2api","vm2api_connection_id":"primary"}`,
		`{"enabled":true,"protection_enabled":false,"codex_ticket_enabled":false,"proxy_mode":"preserve","execution_mode":"vm2api"}`,
		`{"enabled":true,"protection_enabled":false,"codex_ticket_enabled":false,"proxy_mode":"preserve","execution_mode":"unknown"}`,
	} {
		before := repo.value
		rec = serveImportSettings(t, h, http.MethodPut, invalid)
		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		require.Equal(t, before, repo.value)
	}
}
