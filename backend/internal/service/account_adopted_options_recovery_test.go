//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestClaudeToolRecoveryAdoptedOptionsValidation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		platform string
		typ      string
		extra    map[string]any
		shadow   bool
		valid    bool
	}{
		{"opt in", PlatformAnthropic, AccountTypeAPIKey, map[string]any{"claude_tool_text_recovery": true}, false, true},
		{"disabled legacy", PlatformOpenAI, AccountTypeOAuth, map[string]any{"claude_tool_text_recovery": false}, false, true},
		{"strict bool", PlatformAnthropic, AccountTypeAPIKey, map[string]any{"claude_tool_text_recovery": "true"}, false, false},
		{"other platform", PlatformOpenAI, AccountTypeAPIKey, map[string]any{"claude_tool_text_recovery": true}, false, false},
		{"oauth", PlatformAnthropic, AccountTypeOAuth, map[string]any{"claude_tool_text_recovery": true}, false, false},
		{"shadow", PlatformAnthropic, AccountTypeAPIKey, map[string]any{"claude_tool_text_recovery": true}, true, false},
		{"vm", PlatformAnthropic, AccountTypeAPIKey, map[string]any{"claude_tool_text_recovery": true, "execution_mode": "vm2api"}, false, false},
		{"raw", PlatformAnthropic, AccountTypeAPIKey, map[string]any{"claude_tool_text_recovery": true, "anthropic_payload_passthrough": true, "anthropic_passthrough": true}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := &Account{Platform: tc.platform, Type: tc.typ, Extra: tc.extra}
			if tc.shadow {
				id := int64(9)
				account.ParentAccountID = &id
			}
			err := validateAccountAdoptedOptions(account)
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}
