package service

// Token 交接后只保留非秘密身份字段，使独享校验不依赖已清理的 JWT。
func VM2APIIdentityMetadata(a *Account) map[string]any {
	out := map[string]any{}
	if a == nil {
		return out
	}
	for _, key := range []string{"account_uuid", "org_uuid", "chatgpt_account_id", "chatgpt_user_id", "account_id", "email", "email_address", "chatgpt_plan_type", "subscription_tier"} {
		if value := a.GetCredential(key); value != "" {
			out[key] = value
		}
	}
	if a.Platform == PlatformOpenAI {
		for _, key := range []string{"id_token", "access_token"} {
			claims := sharedOpenAIPlanClaims(a.GetCredential(key))
			if claims == nil {
				continue
			}
			if id, _ := out["chatgpt_account_id"].(string); id != "" && claims.ChatGPTAccountID != "" && id != claims.ChatGPTAccountID {
				continue
			}
			if out["chatgpt_account_id"] == nil && claims.ChatGPTAccountID != "" {
				out["chatgpt_account_id"] = claims.ChatGPTAccountID
			}
			if out["chatgpt_user_id"] == nil && claims.ChatGPTUserID != "" {
				out["chatgpt_user_id"] = claims.ChatGPTUserID
			}
			if out["chatgpt_plan_type"] == nil && claims.ChatGPTPlanType != "" {
				out["chatgpt_plan_type"] = claims.ChatGPTPlanType
			}
		}
	}
	return out
}
