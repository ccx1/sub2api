package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSchedulerMetadataExcludesCPSCookieState(t *testing.T) {
	account := service.Account{ID: 91, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Extra: map[string]any{
		service.OpenAICPSCookieStateExtraKey: map[string]any{"cookies": []any{"secret"}},
		service.OpenAICPSEnabledExtraKey:     true,
	}}
	metadata := buildSchedulerMetadataAccount(account)
	require.NotContains(t, metadata.Extra, service.OpenAICPSCookieStateExtraKey)
	require.Equal(t, true, metadata.Extra[service.OpenAICPSEnabledExtraKey])
}
