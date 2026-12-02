//go:build unit

package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestUpdateSettingsCreditDisplayRoundTripAndOmitted(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{})
	response := doUpdateSettings(t, h, map[string]any{"credit_display": map[string]any{"mode": "diamond", "scope": "users"}}, nil)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), `"symbol":"💎"`)
	var saved service.CreditDisplaySettings
	require.NoError(t, json.Unmarshal([]byte(repo.values[service.SettingKeyCreditDisplay]), &saved))
	require.Equal(t, "diamond", saved.Mode)
	require.Equal(t, "users", saved.Scope)

	response = doUpdateSettings(t, h, map[string]any{"risk_control_enabled": true}, nil)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var kept service.CreditDisplaySettings
	require.NoError(t, json.Unmarshal([]byte(repo.values[service.SettingKeyCreditDisplay]), &kept))
	require.Equal(t, saved, kept)

	get := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(get)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/settings", nil)
	h.GetSettings(c)
	require.Equal(t, http.StatusOK, get.Code)
	require.Contains(t, get.Body.String(), `"symbol":"💎"`)
	require.Contains(t, diffSettings(
		&service.SystemSettings{CreditDisplay: service.CreditDisplaySettings{Scope: "users", Mode: "diamond", Name: "钻石", Symbol: "💎", Position: "prefix"}},
		&service.SystemSettings{CreditDisplay: service.CreditDisplaySettings{Scope: "all", Mode: "diamond", Name: "钻石", Symbol: "💎", Position: "prefix"}},
		nil, nil, UpdateSettingsRequest{},
	), "credit_display")
}

func TestUpdateSettingsCreditDisplayRejectsInvalidWithoutWriting(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{service.SettingKeyCreditDisplay: `{"mode":"diamond"}`})
	for _, cfg := range []map[string]any{
		{"mode": "invalid"},
		{"mode": "custom", "name": "星光", "symbol": "x", "position": "invalid"},
		{"mode": "custom", "name": "星光", "symbol": "x\ny", "position": "suffix"},
		{"mode": "diamond", "scope": "admins"},
	} {
		response := doUpdateSettings(t, h, map[string]any{"credit_display": cfg}, nil)
		require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
		require.Contains(t, response.Body.String(), "INVALID_CREDIT_DISPLAY")
		require.Equal(t, `{"mode":"diamond"}`, repo.values[service.SettingKeyCreditDisplay])
	}
}
