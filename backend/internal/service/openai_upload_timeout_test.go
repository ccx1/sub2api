package service

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestOpenAIUploadTimeoutValidationAndInheritance(t *testing.T) {
	svc := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{OpenAIUploadTimeoutSeconds: 45}}}
	for _, raw := range []any{nil, 0, int64(60), float64(1800), json.Number("120")} {
		extra := map[string]any{OpenAIUploadTimeoutExtraKey: raw}
		require.NoError(t, ValidateOpenAIUploadTimeoutExtra(PlatformOpenAI, extra))
		want := 45
		if raw != nil {
			want, _ = openAIUploadTimeoutValue(raw)
		}
		require.Equal(t, time.Duration(want)*time.Second, svc.openAIUploadTimeout(&Account{Extra: extra}))
	}
	for _, raw := range []any{-1, 1801, 0.5, "60", true, math.NaN(), math.Inf(1), json.Number("bad")} {
		require.Error(t, ValidateOpenAIUploadTimeoutExtra(PlatformOpenAI, map[string]any{OpenAIUploadTimeoutExtraKey: raw}))
	}
	require.Error(t, ValidateOpenAIUploadTimeoutExtra(PlatformAnthropic, map[string]any{OpenAIUploadTimeoutExtraKey: 60}))
}

func TestOpenAIUploadTimeoutImportRoundTripAndRuntime(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled = true
	settings.Extra = map[string]any{OpenAIUploadTimeoutExtraKey: 75}
	svc, _ := accountImportDefaultTestService(t, settings)
	saved, err := svc.settingService.UpdateAccountImportSettings(t.Context(), settings)
	require.NoError(t, err)
	require.NotNil(t, saved)
	for _, explicit := range []map[string]any{nil, {OpenAIUploadTimeoutExtraKey: 0}, {OpenAIUploadTimeoutExtraKey: nil}, {OpenAIUploadTimeoutExtraKey: 120}} {
		input := accountImportDefaultTestInput()
		input.Extra = explicit
		account, err := svc.CreateAccount(t.Context(), input)
		require.NoError(t, err)
		want := 75
		if explicit != nil {
			want = 45
			if raw := explicit[OpenAIUploadTimeoutExtraKey]; raw != nil {
				want, _ = openAIUploadTimeoutValue(raw)
			}
		}
		gateway := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{OpenAIUploadTimeoutSeconds: 45}}}
		require.Equal(t, time.Duration(want)*time.Second, gateway.openAIUploadTimeout(account))
	}
}
