package dto

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAccountFromServiceShallowRedactsRetiredModeExtra(t *testing.T) {
	source := &service.Account{
		ID: 9, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
		Credentials: map[string]any{"access_token": "secret"},
		Extra: map[string]any{
			"openai_cps_cookie_state": map[string]any{"cookies": []any{"secret"}},
			"openai_cps_enabled":      true, "openai_cps_profile": "legacy-profile", "custom": "keep",
		},
	}
	got := AccountFromServiceShallow(source)
	require.NotContains(t, got.Extra, "openai_cps_cookie_state")
	require.NotContains(t, got.Extra, "openai_cps_enabled")
	require.NotContains(t, got.Extra, "openai_cps_profile")
	require.Equal(t, "keep", got.Extra["custom"])
	require.Contains(t, source.Extra, "openai_cps_cookie_state")
}
