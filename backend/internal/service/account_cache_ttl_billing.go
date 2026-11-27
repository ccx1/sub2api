package service

const cacheTTLBillingFromRequestExtraKey = "cache_ttl_billing_from_request"

func (a *Account) IsCacheTTLBillingFromRequestEnabled() bool {
	if a == nil || a.Platform != PlatformAnthropic || a.Type != AccountTypeAPIKey {
		return false
	}
	enabled, _ := a.Extra[cacheTTLBillingFromRequestExtraKey].(bool)
	return enabled
}
