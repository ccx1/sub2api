package service

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAICPSContractMatchesSource(t *testing.T) {
	body := []byte(`{ "model":"gpt-5", "store":true, "temperature":0.2, "max_output_tokens":400, "prompt_cache_retention":"24h", "prompt_cache_key":"keep", "input":[{"type":"message","role":"system","status":"completed","content":[{"type":"input_text","text":"hello"}]},{"type":"reasoning","status":"completed","encrypted_content":"abc","content":[{"type":"text","text":"redundant"}],"summary":[]},{"type":"reasoning","status":"completed","content":[{"type":"text","text":"cannot discard"}]}], "tools":[{"type":"function","name":"test","parameters":{"temperature":{"type":"number"},"max_output_tokens":{"type":"string"}}}], "future": { "opaque": " x " } }`)
	got, err := normalizeOpenAICPSBody(body)
	require.NoError(t, err)
	require.True(t, gjson.GetBytes(got, "store").Bool())
	require.Equal(t, "developer", gjson.GetBytes(got, "input.0.role").String())
	require.Equal(t, "completed", gjson.GetBytes(got, "input.0.status").String())
	require.False(t, gjson.GetBytes(got, "input.1.status").Exists())
	require.False(t, gjson.GetBytes(got, "input.1.content").Exists())
	require.Equal(t, "abc", gjson.GetBytes(got, "input.1.encrypted_content").String())
	require.Equal(t, "cannot discard", gjson.GetBytes(got, "input.2.content.0.text").String())
	for _, field := range []string{"temperature", "max_output_tokens", "prompt_cache_retention"} {
		require.False(t, gjson.GetBytes(got, field).Exists())
	}
	require.Equal(t, "keep", gjson.GetBytes(got, "prompt_cache_key").String())
	require.Contains(t, string(got), `"future": { "opaque": " x " }`)
	require.Contains(t, string(got), `"parameters":{"temperature":{"type":"number"},"max_output_tokens":{"type":"string"}}`)
}

func TestOpenAICPSContractExpandsStringAndOnlyExplicitSystem(t *testing.T) {
	got, err := normalizeOpenAICPSBody([]byte(`{"input":"hello\nworld"}`))
	require.NoError(t, err)
	require.False(t, gjson.GetBytes(got, "store").Bool())
	require.Equal(t, "message", gjson.GetBytes(got, "input.0.type").String())
	require.Equal(t, "user", gjson.GetBytes(got, "input.0.role").String())
	require.Equal(t, "hello\nworld", gjson.GetBytes(got, "input.0.content.0.text").String())
	got, err = normalizeOpenAICPSBody([]byte(`{"store":null,"input":[{"role":"system","content":"leave"},{"type":"reasoning","encrypted_content":" ","content":["leave"]},{"type":"reasoning","encrypted_content":"yes","content":[]}],"tools":[{"type":"image_generation","size":"1024x1024"}]}`))
	require.NoError(t, err)
	require.Equal(t, gjson.Null, gjson.GetBytes(got, "store").Type)
	require.Equal(t, "system", gjson.GetBytes(got, "input.0.role").String())
	require.Equal(t, 1, len(gjson.GetBytes(got, "input.1.content").Array()))
	require.True(t, gjson.GetBytes(got, "input.2.content").Exists())
	require.Equal(t, "image_generation", gjson.GetBytes(got, "tools.0.type").String())
}

func TestOpenAICPSContractPreservesNoopBytes(t *testing.T) {
	body := []byte("{\n  \"store\": false, \"model\": \"gpt-5\", \"input\": []\n}")
	got, err := normalizeOpenAICPSBody(body)
	require.NoError(t, err)
	require.Equal(t, string(body), string(got))
	for _, value := range []string{"[]", "null", "bad", `{"input":`} {
		_, err := normalizeOpenAICPSBody([]byte(value))
		require.Error(t, err, value)
	}
	require.False(t, strings.Contains(string(got), "temperature"))
}

func TestOpenAICPSContractDoesNotGuessInvalidHistoryShape(t *testing.T) {
	body := []byte(`{"store":false,"input":{"type":"reasoning","status":"completed","content":["keep"],"encrypted_content":"yes"}}`)
	got, err := normalizeOpenAICPSBody(body)
	require.NoError(t, err)
	require.Equal(t, string(body), string(got))
	got, err = normalizeOpenAICPSBody([]byte(`{"input":[{"type":"reasoning","encrypted_content":123,"content":["keep"]}]}`))
	require.NoError(t, err)
	require.Equal(t, "keep", gjson.GetBytes(got, "input.0.content.0").String())
}
