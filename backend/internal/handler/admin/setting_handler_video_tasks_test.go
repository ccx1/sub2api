//go:build unit

package admin

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func readVideoTasksSetting(t *testing.T, h *SettingHandler) bool {
	t.Helper()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/settings", nil)
	h.GetSettings(c)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	value := gjson.Get(rec.Body.String(), "data.video_tasks_enabled")
	require.True(t, value.Type == gjson.False || value.Type == gjson.True, "the flag must be a JSON boolean")
	return value.Bool()
}

func TestSettingsVideoTasksDefaultsRoundTripAndOmission(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{})
	require.False(t, readVideoTasksSetting(t, h))
	for _, enabled := range []bool{true, false} {
		before, err := h.settingService.GetAllSettings(t.Context())
		require.NoError(t, err)
		rec := doUpdateSettings(t, h, map[string]any{"video_tasks_enabled": enabled}, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, enabled, gjson.Get(rec.Body.String(), "data.video_tasks_enabled").Bool())
		require.Equal(t, enabled, repo.values[service.SettingKeyVideoTasksEnabled] == "true")
		require.Equal(t, enabled, readVideoTasksSetting(t, h))
		after, err := h.settingService.GetAllSettings(t.Context())
		require.NoError(t, err)
		require.Contains(t, diffSettings(before, after, nil, nil, UpdateSettingsRequest{}), "video_tasks_enabled")
		public, err := h.settingService.GetPublicSettings(t.Context())
		require.NoError(t, err)
		require.Equal(t, enabled, public.VideoTasksEnabled)
		injected, err := h.settingService.GetPublicSettingsForInjection(t.Context())
		require.NoError(t, err)
		require.Equal(t, enabled, injected.(*service.PublicSettingsInjectionPayload).VideoTasksEnabled)
		rec = doUpdateSettings(t, h, map[string]any{"site_name": "video setting retained"}, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, enabled, gjson.Get(rec.Body.String(), "data.video_tasks_enabled").Bool())
		require.Equal(t, enabled, h.settingService.IsVideoTasksEnabled(t.Context()))
	}
}

func TestSettingsVideoTasksRejectsNonBoolean(t *testing.T) {
	for _, value := range []any{"true", 1, []bool{true}} {
		h, repo := newStepUpSwitchTestHandler(t, map[string]string{service.SettingKeyVideoTasksEnabled: "false"})
		rec := doUpdateSettings(t, h, map[string]any{"video_tasks_enabled": value}, nil)
		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		require.Equal(t, "false", repo.values[service.SettingKeyVideoTasksEnabled])
	}
}
