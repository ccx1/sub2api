package dto

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAccountFromServiceShallowRedactsCPSCookieState(t *testing.T) {
	source := &service.Account{
		ID: 9, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
		Credentials: map[string]any{"access_token": "secret"},
		Extra:       map[string]any{service.OpenAICPSCookieStateExtraKey: map[string]any{"cookies": []any{"secret"}}, service.OpenAICPSEnabledExtraKey: true, "custom": "keep"},
	}
	got := AccountFromServiceShallow(source)
	require.NotContains(t, got.Extra, service.OpenAICPSCookieStateExtraKey)
	require.Equal(t, true, got.Extra[service.OpenAICPSEnabledExtraKey])
	require.Equal(t, "keep", got.Extra["custom"])
}
