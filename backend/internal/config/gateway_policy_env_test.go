package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadGatewayPinPolicyFromEnvironment(t *testing.T) {
	resetViperWithJWTSecret(t)
	t.Setenv("GATEWAY_CODEX_GATEWAY_PIN_SOURCE_SELECTION", "groups")
	t.Setenv("GATEWAY_CODEX_GATEWAY_PIN_TARGET_SELECTION", "groups")
	t.Setenv("GATEWAY_CODEX_GATEWAY_PIN_SOURCE_GROUP_IDS", "11,12")
	t.Setenv("GATEWAY_CODEX_GATEWAY_PIN_TARGET_GROUP_IDS", "21,22")
	t.Setenv("GATEWAY_CODEX_GATEWAY_PIN_REPLACE_TICKET_COOKIE", "false")
	cfg, err := Load()
	require.NoError(t, err)
	pin := cfg.Gateway.CodexGatewayPin
	require.Equal(t, "groups", pin.SourceSelection)
	require.Equal(t, "groups", pin.TargetSelection)
	require.Equal(t, []int64{11, 12}, pin.SourceGroupIDs)
	require.Equal(t, []int64{21, 22}, pin.TargetGroupIDs)
	require.NotNil(t, pin.ReplaceTicketCookie)
	require.False(t, pin.ReplaceTicketCookieEnabled())
	require.False(t, pin.Enabled)
}

func TestLoadCodexTicketPoolPolicyFromEnvironment(t *testing.T) {
	resetViperWithJWTSecret(t)
	t.Setenv("GATEWAY_OPENAI_CODEX_TICKET_ACCOUNT_POOL_CAPACITY", "12")
	t.Setenv("GATEWAY_OPENAI_CODEX_TICKET_HISTORICAL_TICKET_VALIDITY_SECONDS", "3600")
	t.Setenv("GATEWAY_OPENAI_CODEX_TICKET_COOKIE_REFRESH_MODE", CodexTicketCookieReuseOnRefresh)
	cfg, err := Load()
	require.NoError(t, err)
	ticket := cfg.Gateway.OpenAICodexTicket
	require.Equal(t, 12, ticket.AccountPoolCapacity)
	require.Equal(t, 3600, ticket.HistoricalTicketValiditySeconds)
	require.Equal(t, CodexTicketCookieReuseOnRefresh, ticket.CookieRefreshMode)
	require.False(t, ticket.Enabled)
}

func TestLoadGatewayRecoveryPolicyFromEnvironment(t *testing.T) {
	resetViperWithJWTSecret(t)
	t.Setenv("GATEWAY_OPENAI_400_OMIT_ENCRYPTED_HISTORY_ENABLED", "true")
	t.Setenv("GATEWAY_OPENAI_409_OMIT_ENCRYPTED_HISTORY_ENABLED", "true")
	t.Setenv("GATEWAY_OPENAI_WS_SMART_PROTOCOL_ENABLED", "true")
	t.Setenv("GATEWAY_OPENAI_WS_SMART_PROTOCOL_MODE", "shadow")
	t.Setenv("GATEWAY_OPENAI_WS_SMART_PROTOCOL_LARGE_OUTPUT_THRESHOLD", "16384")
	t.Setenv("GATEWAY_OPENAI_WS_SMART_PROTOCOL_LONG_CONTEXT_BYTES", "65536")
	cfg, err := Load()
	require.NoError(t, err)
	require.True(t, cfg.Gateway.OpenAI400OmitEncryptedHistoryEnabled)
	require.True(t, cfg.Gateway.OpenAI409OmitEncryptedHistoryEnabled)
	require.Equal(t, GatewayOpenAIWSSmartProtocolConfig{
		Enabled: true, Mode: "shadow", LargeOutputThreshold: 16384, LongContextBytes: 65536,
	}, cfg.Gateway.OpenAIWS.SmartProtocol)
}

func TestLoadGatewayPolicyKeepsAbsentDefaults(t *testing.T) {
	resetViperWithJWTSecret(t)
	cfg, err := Load()
	require.NoError(t, err)
	require.Nil(t, cfg.Gateway.CodexGatewayPin.ReplaceTicketCookie)
	require.True(t, cfg.Gateway.CodexGatewayPin.ReplaceTicketCookieEnabled())
	require.Empty(t, cfg.Gateway.CodexGatewayPin.SourceGroupIDs)
	require.Empty(t, cfg.Gateway.CodexGatewayPin.TargetGroupIDs)
	require.Equal(t, GatewayOpenAIWSSmartProtocolConfig{}, cfg.Gateway.OpenAIWS.SmartProtocol)
	require.False(t, cfg.Gateway.OpenAI400OmitEncryptedHistoryEnabled)
	require.False(t, cfg.Gateway.OpenAI409OmitEncryptedHistoryEnabled)
	require.Zero(t, cfg.Gateway.OpenAICodexTicket.AccountPoolCapacity)
	require.Equal(t, DefaultCodexTicketHistoricalValiditySeconds, cfg.Gateway.OpenAICodexTicket.HistoricalTicketValiditySeconds)
	require.Equal(t, CodexTicketCookieFreshPerTicket, cfg.Gateway.OpenAICodexTicket.CookieRefreshMode)
}

func TestLoadGatewayPolicyEnvironmentOverridesYAMLWithFalseAndZero(t *testing.T) {
	resetViperWithJWTSecret(t)
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`gateway:
  openai_400_omit_encrypted_history_enabled: true
  openai_409_omit_encrypted_history_enabled: true
  codex_gateway_pin:
    replace_ticket_cookie: true
  openai_codex_ticket:
    account_pool_capacity: 12
    cookie_refresh_mode: reuse_on_refresh
  openai_ws:
    smart_protocol:
      enabled: true
      mode: shadow
      large_output_threshold: 16384
      long_context_bytes: 65536
`), 0o600))
	t.Setenv("CONFIG_FILE", path)
	for key, value := range map[string]string{
		"GATEWAY_OPENAI_400_OMIT_ENCRYPTED_HISTORY_ENABLED":       "false",
		"GATEWAY_OPENAI_409_OMIT_ENCRYPTED_HISTORY_ENABLED":       "false",
		"GATEWAY_CODEX_GATEWAY_PIN_REPLACE_TICKET_COOKIE":         "false",
		"GATEWAY_OPENAI_CODEX_TICKET_ACCOUNT_POOL_CAPACITY":       "0",
		"GATEWAY_OPENAI_WS_SMART_PROTOCOL_ENABLED":                "false",
		"GATEWAY_OPENAI_WS_SMART_PROTOCOL_LARGE_OUTPUT_THRESHOLD": "0",
		"GATEWAY_OPENAI_WS_SMART_PROTOCOL_LONG_CONTEXT_BYTES":     "0",
	} {
		t.Setenv(key, value)
	}
	cfg, err := Load()
	require.NoError(t, err)
	require.False(t, cfg.Gateway.OpenAI400OmitEncryptedHistoryEnabled)
	require.False(t, cfg.Gateway.OpenAI409OmitEncryptedHistoryEnabled)
	require.False(t, cfg.Gateway.CodexGatewayPin.ReplaceTicketCookieEnabled())
	require.Zero(t, cfg.Gateway.OpenAICodexTicket.AccountPoolCapacity)
	require.Equal(t, CodexTicketCookieReuseOnRefresh, cfg.Gateway.OpenAICodexTicket.CookieRefreshMode)
	require.Equal(t, GatewayOpenAIWSSmartProtocolConfig{Mode: "shadow"}, cfg.Gateway.OpenAIWS.SmartProtocol)
}

func TestLoadGatewayPolicyRejectsInvalidEnvironment(t *testing.T) {
	for _, tc := range []struct{ key, value, want string }{
		{"GATEWAY_OPENAI_WS_SMART_PROTOCOL_MODE", "invalid", "smart_protocol.mode"},
		{"GATEWAY_OPENAI_WS_SMART_PROTOCOL_LARGE_OUTPUT_THRESHOLD", "-1", "thresholds must not be negative"},
		{"GATEWAY_CODEX_GATEWAY_PIN_SOURCE_GROUP_IDS", "-1", "astra_group_selection_invalid"},
		{"GATEWAY_OPENAI_CODEX_TICKET_COOKIE_REFRESH_MODE", "invalid", "Cookie"},
		{"GATEWAY_OPENAI_CODEX_TICKET_ACCOUNT_POOL_CAPACITY", "-1", "account_pool_capacity"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			resetViperWithJWTSecret(t)
			t.Setenv(tc.key, tc.value)
			_, err := Load()
			require.ErrorContains(t, err, tc.want)
		})
	}
}
