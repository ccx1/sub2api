package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDeepseekObservationFollowsCredentialAndEgressIdentity(t *testing.T) {
	for _, change := range []string{"unchanged", "credentials", "proxy", "pool", "region", "platform"} {
		t.Run(change, func(t *testing.T) {
			previous := &Account{Platform: PlatformDeepseek, Type: AccountTypeAPIKey,
				Credentials: map[string]any{"base_url": "https://fixture.invalid", "api_key": "fixture"},
				Extra:       map[string]any{deepseekToolsSupportedExtraKey: true}}
			next := cloneOpenAICodexTicketAccount(previous)
			switch change {
			case "credentials":
				next.Credentials["api_key"] = "rotated"
			case "proxy":
				next.ProxyID = new(int64(9))
			case "pool":
				next.Extra[RandomProxyPoolIDsExtraKey] = []int64{9}
			case "region":
				next.Extra[ProxyRegionCountryExtraKey] = "US"
			case "platform":
				next.Platform = PlatformOpenAI
			default:
				delete(next.Extra, deepseekToolsSupportedExtraKey)
			}
			preserveDeepseekToolsObservation(previous, next)
			_, present := next.Extra[deepseekToolsSupportedExtraKey]
			require.Equal(t, change == "unchanged", present)
			require.Equal(t, true, previous.Extra[deepseekToolsSupportedExtraKey])
		})
	}
}

func TestDeepseekBulkRoutingUpdatesPreserveUnrelatedObservations(t *testing.T) {
	require.False(t, hasDeepseekToolsRoutingUpdate(nil))
	require.False(t, hasDeepseekToolsRoutingUpdate(map[string]any{"unrelated": true, PrismBrowserEnabledKey: true}))
	for _, key := range []string{ProxyModeExtraKey, RandomProxyPoolScopeExtraKey, RandomProxyPoolIDsExtraKey,
		RandomProxyGroupIDExtraKey, RandomProxyEmptyPoolPolicyExtraKey, RandomProxyRegionFallbackExtraKey,
		ProxyRegionModeExtraKey, ProxyRegionCountryExtraKey, ProxyRegionFallbackCountryExtraKey} {
		require.True(t, hasDeepseekToolsRoutingUpdate(map[string]any{key: nil}), key)
	}
}
