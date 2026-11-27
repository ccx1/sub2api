package service

import "slices"

// 合并回源结果只读；每个等待方获得独立的票据、代理和状态字段。
func cloneSchedulerFallbackAccount(account Account) Account {
	account.Credentials = cloneAccountImportMap(account.Credentials)
	account.Extra = cloneAccountImportMap(account.Extra)
	account.GroupIDs = slices.Clone(account.GroupIDs)
	account.AccountGroups = slices.Clone(account.AccountGroups)
	for i := range account.AccountGroups {
		account.AccountGroups[i].AllowedModels = slices.Clone(account.AccountGroups[i].AllowedModels)
	}
	account.Proxy = cloneAccountValuePointer(account.Proxy)
	account.ProxyID = cloneAccountValuePointer(account.ProxyID)
	account.ProxyFallbackOriginID = cloneAccountValuePointer(account.ProxyFallbackOriginID)
	account.ProxyFallbackOriginName = cloneAccountValuePointer(account.ProxyFallbackOriginName)
	account.Notes = cloneAccountValuePointer(account.Notes)
	account.LoadFactor = cloneAccountValuePointer(account.LoadFactor)
	account.RateMultiplier = cloneAccountValuePointer(account.RateMultiplier)
	account.GroupRateMultiplier = cloneAccountValuePointer(account.GroupRateMultiplier)
	account.ParentAccountID = cloneAccountValuePointer(account.ParentAccountID)
	account.LastUsedAt = cloneAccountValuePointer(account.LastUsedAt)
	account.ExpiresAt = cloneAccountValuePointer(account.ExpiresAt)
	account.RateLimitedAt = cloneAccountValuePointer(account.RateLimitedAt)
	account.RateLimitResetAt = cloneAccountValuePointer(account.RateLimitResetAt)
	account.OverloadUntil = cloneAccountValuePointer(account.OverloadUntil)
	account.TempUnschedulableUntil = cloneAccountValuePointer(account.TempUnschedulableUntil)
	account.SessionWindowStart = cloneAccountValuePointer(account.SessionWindowStart)
	account.SessionWindowEnd = cloneAccountValuePointer(account.SessionWindowEnd)
	return account
}
