package service

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// OAuth 身份优先使用稳定上游标识；JWT 只提取描述字段，不作为认证依据。
func ExclusiveUpstreamIdentity(platform string, credentials map[string]any, kinds ...string) string {
	value := func(key string) string { v, _ := credentials[key].(string); return strings.TrimSpace(v) }
	kind := AccountTypeOAuth
	if len(kinds) > 0 {
		kind = kinds[0]
	} else if value("api_key") != "" && value("access_token") == "" {
		kind = AccountTypeAPIKey
	}
	if kind == AccountTypeAPIKey {
		if key := value("api_key"); key != "" {
			return exclusiveIdentityHash(platform, "apikey", key)
		}
		return ""
	}
	switch platform {
	case PlatformOpenAI:
		account, user := value("chatgpt_account_id"), value("chatgpt_user_id")
		if account == "" {
			account = value("account_id")
		}
		for _, key := range []string{"id_token", "access_token"} {
			claims := sharedOpenAIPlanClaims(value(key))
			if claims == nil {
				continue
			}
			if account != "" && claims.ChatGPTAccountID != "" && account != claims.ChatGPTAccountID {
				return ""
			}
			if user != "" && claims.ChatGPTUserID != "" && user != claims.ChatGPTUserID {
				return ""
			}
			if account == "" {
				account = claims.ChatGPTAccountID
			}
			if user == "" {
				user = claims.ChatGPTUserID
			}
		}
		if account != "" && user != "" {
			return exclusiveIdentityHash(platform, "oauth", account, user)
		}
	case PlatformAnthropic:
		if value("org_uuid") != "" && value("account_uuid") != "" {
			return exclusiveIdentityHash(platform, "oauth", value("org_uuid"), value("account_uuid"))
		}
	case PlatformGemini, PlatformAntigravity:
		email := strings.ToLower(value("email"))
		if email == "" {
			email = strings.ToLower(value("email_address"))
		}
		if email != "" && value("project_id") != "" {
			return exclusiveIdentityHash(platform, "oauth", email, value("project_id"))
		}
	case PlatformGrok:
		if id := value("account_id"); id != "" {
			return exclusiveIdentityHash(platform, "oauth", id)
		}
	}
	return ""
}
func exclusiveIdentityHash(platform, kind string, parts ...string) string {
	hash := sha256.Sum256([]byte(platform + "\x00" + kind + "\x00" + strings.Join(parts, "\x00")))
	return platform + ":" + kind + ":" + hex.EncodeToString(hash[:])
}
