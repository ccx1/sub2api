package dto

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAccountFromService_CodexTicketSwitch(t *testing.T) {
	parentID := int64(7)
	for _, tc := range []struct {
		name     string
		platform string
		kind     string
		parentID *int64
		extra    map[string]any
		want     *bool
	}{
		{"disabled", service.PlatformOpenAI, service.AccountTypeOAuth, nil, map[string]any{service.OpenAICodexTicketEnabledExtraKey: false}, boolPointer(false)},
		{"enabled", service.PlatformOpenAI, service.AccountTypeOAuth, nil, map[string]any{service.OpenAICodexTicketEnabledExtraKey: true}, boolPointer(true)},
		{"inherited", service.PlatformOpenAI, service.AccountTypeOAuth, nil, nil, boolPointer(true)},
		{"bps blocks tickets", service.PlatformOpenAI, service.AccountTypeOAuth, nil, map[string]any{"openai_excel_bps": true}, boolPointer(false)},
		{"siwc blocks tickets", service.PlatformOpenAI, service.AccountTypeOAuth, nil, map[string]any{service.OpenAISIWCEnabledKey: true}, boolPointer(false)},
		{"setup token disabled", service.PlatformOpenAI, service.AccountTypeSetupToken, nil, map[string]any{service.OpenAICodexTicketEnabledExtraKey: false}, boolPointer(false)},
		{"api key", service.PlatformOpenAI, service.AccountTypeAPIKey, nil, nil, nil},
		{"other platform", service.PlatformAnthropic, service.AccountTypeOAuth, nil, nil, nil},
		{"shadow", service.PlatformOpenAI, service.AccountTypeOAuth, &parentID, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := &service.Account{ID: 42, Platform: tc.platform, Type: tc.kind, ParentAccountID: tc.parentID, Extra: tc.extra}
			for _, mapAccount := range []func(*service.Account) *Account{AccountFromServiceShallow, AccountFromService} {
				got := mapAccount(account)
				require.Equal(t, tc.want, got.CodexTicketEnabled)
				body, err := json.Marshal(got)
				require.NoError(t, err)
				var payload map[string]any
				require.NoError(t, json.Unmarshal(body, &payload))
				if tc.want == nil {
					require.NotContains(t, payload, "codex_ticket_enabled")
				} else {
					require.Equal(t, *tc.want, payload["codex_ticket_enabled"])
				}
			}
			require.Equal(t, tc.extra, account.Extra)
		})
	}
}

func boolPointer(value bool) *bool { return &value }
