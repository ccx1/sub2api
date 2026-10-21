//go:build unit

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSchedulerProjectionPreservesCPSModeAndIndependentTicketFlag(t *testing.T) {
	for _, ticket := range []bool{false, true} {
		extra := filterSchedulerExtra(map[string]any{service.OpenAICPSEnabledExtraKey: true, service.OpenAICPSTicketEnabledExtraKey: ticket, "private_unrelated": true})
		account := &service.Account{Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Extra: extra}
		require.True(t, account.IsOpenAICPSModeEnabled())
		require.Equal(t, ticket, account.IsOpenAICPSCodexTicketEnabled())
		require.NotContains(t, extra, "private_unrelated")
	}
}

func TestSchedulerProjectionKeepsSpecialCredentialCPSExclusion(t *testing.T) {
	for _, key := range []string{"auth_mode", "openai_auth_mode"} {
		for _, mode := range []string{service.OpenAIAuthModePersonalAccessToken, service.OpenAIAuthModeAgentIdentity} {
			account := &service.Account{
				Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
				Credentials: filterSchedulerCredentials(map[string]any{key: mode}),
				Extra:       filterSchedulerExtra(map[string]any{service.OpenAICPSEnabledExtraKey: true}),
			}
			require.Equal(t, mode, account.GetCredential(key))
			require.False(t, account.IsOpenAICPSModeEnabled())
		}
	}
}
