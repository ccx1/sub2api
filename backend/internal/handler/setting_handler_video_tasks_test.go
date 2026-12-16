//go:build unit

package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSettingHandlerPublicVideoTasksStrictOptIn(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, stored := range []string{"", "true", "false", "TRUE", "1"} {
		t.Run(stored, func(t *testing.T) {
			repo := &settingHandlerPublicRepoStub{values: map[string]string{service.SettingKeyVideoTasksEnabled: stored}}
			h := NewSettingHandler(service.NewSettingService(repo, &config.Config{}), "test-version")
			router := gin.New()
			router.GET("/api/v1/settings/public", h.GetPublicSettings)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/settings/public", nil))
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			value := gjson.Get(rec.Body.String(), "data.video_tasks_enabled")
			require.True(t, value.Type == gjson.True || value.Type == gjson.False, "public settings must always include the boolean flag")
			require.Equal(t, stored == "true", value.Bool())
		})
	}
}
