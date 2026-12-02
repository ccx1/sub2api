package admin

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func turnLimitPolicyRequest(h *SettingHandler, method, body string) (*httptest.ResponseRecorder, *gin.Context) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(method, "/settings/codex-request-strategy", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	if method == http.MethodPut {
		h.UpdateCodexRequestStrategyPolicy(c)
	} else {
		h.GetCodexRequestStrategyPolicy(c)
	}
	return recorder, c
}

func TestCodexRequestStrategyTurnLimitHandlerDefaultsAndLegacyJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for name, raw := range map[string]string{
		"missing": "",
		"legacy":  `{"enabled":true,"strategy":"native","scope":"dedicated"}`,
	} {
		t.Run(name, func(t *testing.T) {
			repo := &settingHandlerRepoStub{values: map[string]string{service.SettingKeyCodexRequestStrategy: raw}}
			h := &SettingHandler{settingService: service.NewSettingService(repo, &config.Config{})}
			recorder, _ := turnLimitPolicyRequest(h, http.MethodGet, "")
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			field := gjson.Get(recorder.Body.String(), "data.session_turn_limit_recovery_enabled")
			require.True(t, field.Exists(), "旧配置的 GET 也必须公开默认关闭状态")
			require.False(t, field.Bool())
			require.Empty(t, repo.lastUpdates)
			require.Equal(t, raw, repo.values[service.SettingKeyCodexRequestStrategy])
		})
	}
}

func TestCodexRequestStrategyTurnLimitHandlerRoundTripAndAudit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &settingHandlerRepoStub{values: map[string]string{service.SettingKeyCodexTicketPolicy: "unchanged"}}
	h := &SettingHandler{settingService: service.NewSettingService(repo, &config.Config{})}
	for _, enabled := range []bool{false, true} {
		policy := service.DefaultCodexRequestStrategyPolicy()
		policy.Enabled, policy.SessionTurnLimitRecoveryEnabled = enabled, true
		body, err := json.Marshal(policy)
		require.NoError(t, err)
		updated, c := turnLimitPolicyRequest(h, http.MethodPut, string(body))
		require.Equal(t, http.StatusOK, updated.Code, updated.Body.String())
		audit, exists := c.Get("audit_extra")
		require.True(t, exists)
		require.Equal(t, true, audit.(map[string]any)["session_turn_limit_recovery_enabled"])
		require.Equal(t, enabled, audit.(map[string]any)["enabled"])

		restarted := &SettingHandler{settingService: service.NewSettingService(repo, &config.Config{})}
		loaded, _ := turnLimitPolicyRequest(restarted, http.MethodGet, "")
		require.Equal(t, http.StatusOK, loaded.Code)
		require.JSONEq(t, updated.Body.String(), loaded.Body.String())
		require.True(t, gjson.Get(loaded.Body.String(), "data.session_turn_limit_recovery_enabled").Bool())
		require.Equal(t, enabled, gjson.Get(loaded.Body.String(), "data.enabled").Bool())
		require.Len(t, repo.lastUpdates, 1)
		require.Equal(t, "unchanged", repo.values[service.SettingKeyCodexTicketPolicy])
	}
}

func TestCodexRequestStrategyTurnLimitHandlerRejectsInvalidField(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &settingHandlerRepoStub{values: map[string]string{service.SettingKeyCodexRequestStrategy: `{"enabled":false}`}}
	h := &SettingHandler{settingService: service.NewSettingService(repo, &config.Config{})}
	for _, body := range []string{
		`{"session_turn_limit_recovery_enabled":"true"}`,
		`{"session_turn_limit_recovery_enabled":1}`,
		`{"session_turn_limit_recovery_enabled":true,"unknown":true}`,
	} {
		before := maps.Clone(repo.values)
		recorder, _ := turnLimitPolicyRequest(h, http.MethodPut, body)
		require.Equal(t, http.StatusBadRequest, recorder.Code, body)
		require.Equal(t, before, repo.values)
		require.Empty(t, repo.lastUpdates)
	}
}
