package service

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAICPSCookiePrivateStateCannotBeCopiedOrEdited(t *testing.T) {
	extra := map[string]any{OpenAICPSCookieStateExtraKey: map[string]any{"value": "secret"}, OpenAICPSEnabledExtraKey: true, "custom": "keep"}
	copy, err := duplicateAccountExtra(extra)
	require.NoError(t, err)
	require.NotContains(t, copy, OpenAICPSCookieStateExtraKey)
	require.Equal(t, true, copy[OpenAICPSEnabledExtraKey])
	require.Equal(t, "keep", copy["custom"])
	current := map[string]any{OpenAICPSCookieStateExtraKey: "latest-internal"}
	merged := MergeOpenAICodexTicketExtra(map[string]any{OpenAICPSCookieStateExtraKey: "forged"}, current)
	require.Equal(t, "latest-internal", merged[OpenAICPSCookieStateExtraKey])
	created := MergeOpenAICodexTicketExtra(map[string]any{OpenAICPSCookieStateExtraKey: "forged"}, nil)
	require.NotContains(t, created, OpenAICPSCookieStateExtraKey)
}

func TestOpenAICPSCookiePrivateStateIsRedactedAndNeverImported(t *testing.T) {
	extra := map[string]any{OpenAICPSCookieStateExtraKey: map[string]any{"value": "secret"}, "openai_cps_enabled": true, "custom": "keep"}
	redacted := RedactOpenAICPSCookieExtra(extra)
	require.NotContains(t, redacted, OpenAICPSCookieStateExtraKey)
	require.Equal(t, true, redacted[OpenAICPSEnabledExtraKey])
	require.Equal(t, "keep", redacted["custom"])
	require.Contains(t, extra, OpenAICPSCookieStateExtraKey)
	DropOpenAICPSCookieExtra(extra)
	require.NotContains(t, extra, OpenAICPSCookieStateExtraKey)
}

func TestOpenAICPSCookiePrivateStateIsRedactedFromAuditBody(t *testing.T) {
	raw := []byte(`{"extra":{"openai_cps_cookie_state":{"cookies":[{"name":"cf_clearance","value":"private-cps-cookie"}]},"openai_cps_enabled":true}}`)
	redacted := RedactAuditBody(raw, "application/json")
	require.NotContains(t, redacted, "private-cps-cookie")
	require.True(t, strings.Contains(redacted, `"openai_cps_enabled":true`))
}
