package config

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestDeepseekFileQuotaDefaultsAndBounds(t *testing.T) {
	count, size, err := (GatewayConfig{}).DeepseekFileQuota()
	require.NoError(t, err)
	require.Equal(t, 100, count)
	require.EqualValues(t, 1<<30, size)
	for _, cfg := range []GatewayConfig{
		{DeepseekFileMaxCount: -1}, {DeepseekFileMaxBytes: -1},
		{DeepseekFileMaxCount: 10001}, {DeepseekFileMaxBytes: 1<<50 + 1},
	} {
		_, _, err := cfg.DeepseekFileQuota()
		require.Error(t, err)
	}
	count, size, err = (GatewayConfig{DeepseekFileMaxCount: 8, DeepseekFileMaxBytes: 512}).DeepseekFileQuota()
	require.NoError(t, err)
	require.Equal(t, 8, count)
	require.EqualValues(t, 512, size)
}

func TestLoadDeepseekFileSettingsFromEnvironment(t *testing.T) {
	resetViperWithJWTSecret(t)
	t.Setenv("GATEWAY_DEEPSEEK_FILE_MAX_COUNT", "8")
	t.Setenv("GATEWAY_DEEPSEEK_FILE_MAX_BYTES", "512")
	t.Setenv("GATEWAY_ALLOW_UNBILLED_DEEPSEEK_DOCUMENT_PARSING", "true")
	cfg, err := Load()
	require.NoError(t, err)
	count, size, err := cfg.Gateway.DeepseekFileQuota()
	require.NoError(t, err)
	require.Equal(t, 8, count)
	require.EqualValues(t, 512, size)
	require.True(t, cfg.Gateway.AllowUnbilledDeepseekDocumentParsing)
}
