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

func TestSettingHandlerPublicBillingRedeemMerged(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, stored := range []string{"", "true", "false", "invalid"} {
		t.Run(stored, func(t *testing.T) {
			repo := &settingHandlerPublicRepoStub{values: map[string]string{"billing_redeem_merged": stored}}
			h := NewSettingHandler(service.NewSettingService(repo, &config.Config{}), "test-version")
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/settings/public", nil)
			h.GetPublicSettings(c)
			require.Equal(t, http.StatusOK, rec.Code)
			value := gjson.Get(rec.Body.String(), "data.billing_redeem_merged")
			require.True(t, value.Exists(), "public API must include the default false switch")
			require.Equal(t, stored == "true", value.Bool())
		})
	}
}
