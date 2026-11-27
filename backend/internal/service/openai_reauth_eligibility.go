package service

import "strings"

func QualityBPSEligible(account *Account) bool {
	return account != nil && account.Platform == PlatformOpenAI && account.Type == AccountTypeOAuth &&
		!account.IsShadow() && !account.IsOpenAIAgentIdentity() && !account.IsOpenAIPersonalAccessToken() &&
		!strings.EqualFold(strings.TrimSpace(account.GetCredential("plan_type")), "free")
}
