package service

import (
	"encoding/json"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"testing"
)

func TestAccountTimezonePreservesOpaqueEnvironmentFields(t *testing.T) {
	text := "<" + "environment_context>\n<cwd>/tmp/project</cwd>\n<timezone> Asia/Shanghai </timezone>\n<network>x < y & z</network>\n</" + "environment_context>"
	body, err := json.Marshal(map[string]any{"input": []any{map[string]any{"role": "user", "content": text}}, "opaque": "keep"})
	require.NoError(t, err)
	out, changed, err := RewriteOpenAIRequestTimezone(body, "Europe/London")
	require.NoError(t, err)
	require.True(t, changed)
	require.Contains(t, gjson.GetBytes(out, "input.0.content").String(), "<timezone> Europe/London </timezone>")
	require.Contains(t, gjson.GetBytes(out, "input.0.content").String(), "<network>x < y & z</network>")
	require.Equal(t, "keep", gjson.GetBytes(out, "opaque").String())
	_, changed, err = RewriteOpenAIRequestTimezone(out, "Europe/London")
	require.NoError(t, err)
	require.False(t, changed)
}

func TestAccountTimezoneValidationAndDefault(t *testing.T) {
	for _, value := range []any{"Local", "Mars/Invalid", true, 1} {
		require.Error(t, ValidateOpenAIRequestTimezoneExtra(PlatformOpenAI, map[string]any{openAIRequestTimezoneExtraKey: value}))
	}
	require.Error(t, ValidateOpenAIRequestTimezoneExtra(PlatformAnthropic, map[string]any{openAIRequestTimezoneExtraKey: "UTC"}))
	require.NoError(t, ValidateOpenAIRequestTimezoneExtra(PlatformOpenAI, map[string]any{openAIRequestTimezoneExtraKey: ""}))
	a := &Account{Platform: PlatformOpenAI, Extra: map[string]any{openAIRequestTimezoneExtraKey: "America/New_York"}}
	require.Equal(t, "America/New_York", a.OpenAIRequestTimezone())
	a.Extra[openAIRequestTimezoneExtraKey] = ""
	require.Equal(t, DefaultOpenAIRequestTimezone, a.OpenAIRequestTimezone())
}
