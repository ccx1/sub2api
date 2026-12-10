package service

import "reflect"

func hasDeepseekToolsRoutingUpdate(extra map[string]any) bool {
	for _, key := range []string{ProxyModeExtraKey, RandomProxyPoolScopeExtraKey, RandomProxyPoolIDsExtraKey,
		RandomProxyGroupIDExtraKey, RandomProxyEmptyPoolPolicyExtraKey, RandomProxyRegionFallbackExtraKey,
		ProxyRegionModeExtraKey, ProxyRegionCountryExtraKey, ProxyRegionFallbackCountryExtraKey} {
		if _, present := extra[key]; present {
			return true
		}
	}
	return false
}

// 观察值属于探测时的连接身份，表单不能把旧观察带到新账号出口。
func preserveDeepseekToolsObservation(previous, next *Account) {
	if next == nil || next.Extra == nil {
		return
	}
	delete(next.Extra, deepseekToolsSupportedExtraKey)
	if previous == nil || previous.Platform != PlatformDeepseek || next.Platform != PlatformDeepseek ||
		previous.Type != next.Type || !reflect.DeepEqual(previous.Credentials, next.Credentials) ||
		!reflect.DeepEqual(previous.ConfiguredProxySnapshot().ProxyID, next.ConfiguredProxySnapshot().ProxyID) {
		return
	}
	for _, key := range []string{ProxyModeExtraKey, RandomProxyPoolScopeExtraKey, RandomProxyPoolIDsExtraKey,
		RandomProxyGroupIDExtraKey, RandomProxyEmptyPoolPolicyExtraKey, RandomProxyRegionFallbackExtraKey,
		ProxyRegionModeExtraKey, ProxyRegionCountryExtraKey, ProxyRegionFallbackCountryExtraKey} {
		if !reflect.DeepEqual(previous.Extra[key], next.Extra[key]) {
			return
		}
	}
	if supported, ok := previous.Extra[deepseekToolsSupportedExtraKey].(bool); ok {
		next.Extra[deepseekToolsSupportedExtraKey] = supported
	}
}
