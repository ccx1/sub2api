package handler

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSharedImportSchedulingAndSessionPrecedence(t *testing.T) {
	global := &sharedAccountImportDefaults{AccountSchedulingThreshold: json.RawMessage(`80`), OpenAIChatSessionID: new(true)}
	for _, tc := range []struct {
		name, file, choice, want string
		session                  *bool
		wantSession              bool
	}{
		{name: "global", file: `{}`, want: `80`, wantSession: true},
		{name: "choice", file: `{}`, choice: `90`, want: `90`, session: new(false)},
		{name: "file_null_false", file: `{"credentials":{"account_scheduling_threshold":null},"extra":{"openai_chat_session_id":false}}`, choice: `90`, want: `null`, session: new(true)},
		{name: "file_sentinel_true", file: `{"account_scheduling_threshold":60,"credentials":{"account_scheduling_threshold":100},"extra":{"openai_chat_session_id":true}}`, choice: `90`, want: `100`, session: new(false), wantSession: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var object map[string]any
			require.NoError(t, json.Unmarshal([]byte(tc.file), &object))
			credentials, _ := object["credentials"].(map[string]any)
			input := service.SharedPoolAccountInput{Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Credentials: credentials}
			choices := sharedImportDefaults{AccountSchedulingThreshold: json.RawMessage(tc.choice), OpenAIChatSessionID: tc.session}
			require.NoError(t, applySharedImportSchedulingAndSession(&input, choices, object))
			applySharedAccountImportDefaults(&input, global, choices)
			require.JSONEq(t, tc.want, string(input.AccountSchedulingThreshold))
			require.Equal(t, tc.wantSession, *input.OpenAIChatSessionID)
		})
	}
	input := service.SharedPoolAccountInput{Platform: service.PlatformGemini, Type: service.AccountTypeAPIKey}
	applySharedAccountImportDefaults(&input, global, sharedImportDefaults{})
	require.Nil(t, input.AccountSchedulingThreshold, "全局设置不注入不适用平台")
	require.Nil(t, input.OpenAIChatSessionID)
	input = service.SharedPoolAccountInput{Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey}
	applySharedAccountImportDefaults(&input, nil, sharedImportDefaults{})
	require.Nil(t, input.AccountSchedulingThreshold, "关闭总开关/旧设置缺字段不改变原语义")
	require.Nil(t, input.OpenAIChatSessionID)
}

func TestSharedImportSchedulingAndSessionRejectInvalidAndUnsupported(t *testing.T) {
	for _, raw := range []any{false, "80", 0, 101, 80.5, []any{}} {
		input := service.SharedPoolAccountInput{Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey}
		require.Error(t, applySharedImportSchedulingAndSession(&input, sharedImportDefaults{}, map[string]any{sharedImportSchedulingThresholdKey: raw}))
	}
	for _, raw := range []any{nil, "true", 1} {
		input := service.SharedPoolAccountInput{Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey}
		require.Error(t, applySharedImportSchedulingAndSession(&input, sharedImportDefaults{}, map[string]any{"extra": map[string]any{service.OpenAIChatSessionIDExtraKey: raw}}))
	}
	for _, kind := range []string{service.AccountTypeOAuth, service.AccountTypeAPIKey} {
		input := service.SharedPoolAccountInput{Platform: service.PlatformGemini, Type: kind}
		require.Error(t, applySharedImportSchedulingAndSession(&input, sharedImportDefaults{OpenAIChatSessionID: new(false)}, nil))
	}
}
