package admin

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAccountImportSettingsVMRoundTrip(t *testing.T) {
	repo := &accountImportSettingsStore{}
	h := &SettingHandler{settingService: service.NewSettingService(repo, &config.Config{})}
	settings := service.DefaultAccountImportSettings()
	settings.Enabled = true
	settings.ExecutionMode = service.AccountExecutionModeVM2API
	settings.VM2APIConnectionID = " primary "
	settings.ProtectionEnabled = false
	settings.CodexTicketEnabled = false
	settings.Extra = map[string]any{
		"openai_cps_enabled": false, "openai_cps_ticket_enabled": false,
		"openai_prism_browser": false,
	}
	body, err := json.Marshal(settings)
	require.NoError(t, err)
	rec := serveImportSettings(t, h, http.MethodPut, string(body))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotEmpty(t, repo.value)

	rec = serveImportSettings(t, h, http.MethodGet, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var result struct {
		Data service.AccountImportSettings `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	require.Equal(t, service.AccountExecutionModeVM2API, result.Data.ExecutionMode)
	require.Equal(t, "primary", result.Data.VM2APIConnectionID)
	require.False(t, result.Data.CodexTicketEnabled)
	require.False(t, result.Data.ProtectionEnabled)
	require.False(t, result.Data.ExcelBPSEnabled)
	require.NotContains(t, result.Data.Extra, "codex_ticket_enabled")
}

func TestAccountImportSettingsVMRejectsInvalidPayloadWithoutSaving(t *testing.T) {
	for _, test := range []struct {
		name    string
		body    string
		message string
	}{
		{"extra_ticket_flag", `{"enabled":true,"protection_enabled":false,"codex_ticket_enabled":false,"execution_mode":"vm2api","vm2api_connection_id":"primary","proxy_mode":"preserve","extra":{"codex_ticket_enabled":false}}`, "导入默认设置包含不支持的字段: codex_ticket_enabled"},
		{"local_ticket_enabled", `{"enabled":true,"protection_enabled":false,"codex_ticket_enabled":true,"execution_mode":"vm2api","vm2api_connection_id":"primary","proxy_mode":"preserve","extra":{}}`, "VM 导入默认不能同时开启打票、借票、CPS、Excel / BPS 或 Prism"},
		{"missing_connection", `{"enabled":true,"protection_enabled":false,"codex_ticket_enabled":false,"execution_mode":"vm2api","vm2api_connection_id":"","proxy_mode":"preserve","extra":{}}`, "VM 导入默认必须选择有效连接"},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := &accountImportSettingsStore{value: `{"enabled":false,"proxy_mode":"preserve","extra":{}}`}
			before := repo.value
			h := &SettingHandler{settingService: service.NewSettingService(repo, &config.Config{})}
			rec := serveImportSettings(t, h, http.MethodPut, test.body)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			var result struct {
				Message string `json:"message"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
			require.Equal(t, test.message, result.Message)
			require.Equal(t, before, repo.value)
		})
	}
}
