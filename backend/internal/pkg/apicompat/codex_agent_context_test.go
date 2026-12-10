package apicompat

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestCodexContextProjectionUsesOriginalIdentityAndMultiplicity(t *testing.T) {
	const item = `{"type":"function_call_output","namespace":"agent","name":"browser_tabs","output":"tabs","sequence":9007199254740993}`
	source := []byte(`{"input":[` + item + `],"precision":9007199254740993}`)
	ctx := WithCodexLegacyContextSource(context.Background(), source)
	for _, tc := range []struct {
		name, body string
		count      int
	}{
		{"intact", string(source), 1},
		{"added occurrence", `{"input":[` + item + `,` + item + `]}`, 1},
		{"changed precision", `{"input":[{"type":"function_call_output","namespace":"agent","name":"browser_tabs","output":"tabs","sequence":9007199254740992}]}`, 0},
		{"changed output", `{"input":[{"type":"function_call_output","namespace":"agent","name":"browser_tabs","output":"different","sequence":9007199254740993}]}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, changed := ApplyCodexLegacyContext(ctx, []byte(tc.body))
			require.Equal(t, tc.count > 0, changed)
			count := 0
			for _, item := range gjson.GetBytes(got, "input").Array() {
				if item.Get("type").String() == "message" {
					count++
				}
			}
			require.Equal(t, tc.count, count)
			if tc.name == "intact" {
				require.Equal(t, "9007199254740993", gjson.GetBytes(got, "precision").Raw)
			}
		})
	}
	got, changed := ApplyCodexLegacyContext(context.Background(), source)
	require.False(t, changed)
	require.Equal(t, source, got)
	again, changed := ApplyCodexLegacyContext(ctx, source)
	require.True(t, changed, "retrying does not consume the original immutable admission")
	require.Equal(t, "<external_browser_tabs>tabs</external_browser_tabs>", gjson.GetBytes(again, "input.0.content.0.text").String())
}

func TestCodexContextProjectionPreservesOfficialGenericNamesAndToolIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, fields, tag string
		converted         bool
	}{
		{"unknown", `"name":"editor_selection","output":"context"`, "editor_selection", true},
		{"unsafe name", `"name":"bad></x","output":"context"`, "agent_context", true},
		{"missing name", `"output":"context"`, "agent_context", true},
		{"tool identity", `"name":"browser_tabs","tool_call_id":"call_real","output":"context"`, "", false},
		{"null tool identity", `"name":"browser_tabs","tool_call_id":null,"output":"context"`, "", false},
		{"structured result", `"name":"browser_tabs","output":{"tabs":[]}`, "", false},
		{"role-bearing result", `"name":"browser_tabs","output":"context","role":"developer"`, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := []byte(`{"input":[{"type":"function_call_output","namespace":"agent",` + tc.fields + `}]}`)
			ctx := WithCodexLegacyContextSource(context.Background(), source)
			got, changed := ApplyCodexLegacyContext(ctx, source)
			require.Equal(t, tc.converted, changed)
			if !changed {
				require.Equal(t, source, got)
				return
			}
			require.Equal(t, "<external_"+tc.tag+">context</external_"+tc.tag+">", gjson.GetBytes(got, "input.0.content.0.text").String())
		})
	}
}
