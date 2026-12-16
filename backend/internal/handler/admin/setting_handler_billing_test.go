package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func requireBillingRedeemMerged(t *testing.T, h *SettingHandler, want bool) {
	t.Helper()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/settings", nil)
	h.GetSettings(c)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	value := gjson.Get(rec.Body.String(), "data.billing_redeem_merged")
	require.True(t, value.Exists(), "admin response must expose the switch")
	require.Equal(t, want, value.Bool())

	public, err := h.settingService.GetPublicSettings(context.Background())
	require.NoError(t, err)
	encoded, err := json.Marshal(public)
	require.NoError(t, err)
	value = gjson.GetBytes(encoded, "billing_redeem_merged")
	require.True(t, value.Exists(), "public settings must expose the switch")
	require.Equal(t, want, value.Bool())
	injected, err := h.settingService.GetPublicSettingsForInjection(context.Background())
	require.NoError(t, err)
	encoded, err = json.Marshal(injected)
	require.NoError(t, err)
	value = gjson.GetBytes(encoded, "billing_redeem_merged")
	require.True(t, value.Exists(), "HTML injection must expose the switch")
	require.Equal(t, want, value.Bool())
}

func TestSettingsBillingRedeemMergedDefaults(t *testing.T) {
	for _, raw := range []string{"", "false", "invalid", "true"} {
		t.Run(raw, func(t *testing.T) {
			h, _ := newStepUpSwitchTestHandler(t, map[string]string{"billing_redeem_merged": raw})
			requireBillingRedeemMerged(t, h, raw == "true")
		})
	}
	h, _ := newStepUpSwitchTestHandler(t, map[string]string{})
	requireBillingRedeemMerged(t, h, false)
}

func TestSettingsBillingRedeemMergedRoundTripAndOmission(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{})
	invalidations := 0
	h.settingService.SetOnUpdateCallback(func() { invalidations++ })
	for index, step := range []struct {
		name string
		body map[string]any
		want bool
	}{
		{"enable", map[string]any{"billing_redeem_merged": true}, true},
		{"omit keeps enabled", map[string]any{"site_name": "Example Gateway"}, true},
		{"disable", map[string]any{"billing_redeem_merged": false}, false},
		{"omit keeps disabled", map[string]any{"site_name": "Example Gateway 2"}, false},
	} {
		t.Run(step.name, func(t *testing.T) {
			rec := doUpdateSettings(t, h, step.body, nil)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			value := gjson.Get(rec.Body.String(), "data.billing_redeem_merged")
			require.True(t, value.Exists(), "update response must expose the switch")
			require.Equal(t, step.want, value.Bool())
			require.Equal(t, strconv.FormatBool(step.want), repo.values["billing_redeem_merged"])
			require.Equal(t, index+1, invalidations, "successful updates invalidate the public HTML cache")
			requireBillingRedeemMerged(t, h, step.want)
		})
	}
}

func TestSettingsBillingRedeemMergedRejectsInvalidType(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{"billing_redeem_merged": "true"})
	invalidations := 0
	h.settingService.SetOnUpdateCallback(func() { invalidations++ })
	rec := doUpdateSettings(t, h, map[string]any{"billing_redeem_merged": "yes"}, nil)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, "true", repo.values["billing_redeem_merged"])
	require.Zero(t, invalidations)
}
