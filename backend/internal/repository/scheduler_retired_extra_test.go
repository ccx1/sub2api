package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSchedulerMetadataExcludesRetiredModeExtra(t *testing.T) {
	account := service.Account{ID: 91, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Extra: map[string]any{
		"openai_cps_cookie_state": map[string]any{"cookies": []any{"secret"}},
		"openai_cps_enabled":      true, "openai_cps_ticket_enabled": true,
		"openai_cps_profile": "legacy-profile", "openai_cps_tls_strategy": "legacy",
	}}
	metadata := buildSchedulerMetadataAccount(account)
	for key := range account.Extra {
		require.NotContains(t, metadata.Extra, key)
	}
	require.Contains(t, account.Extra, "openai_cps_cookie_state")
}
