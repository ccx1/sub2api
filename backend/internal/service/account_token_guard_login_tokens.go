package service

import (
	"errors"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

func credentialLoginTokens(in map[string]any, email string) (map[string]any, error) {
	for _, key := range []string{"access_token", "refresh_token"} {
		if value, ok := in[key].(string); !ok || strings.TrimSpace(value) == "" {
			return nil, errors.New("登录返回的令牌不完整")
		}
	}
	out := map[string]any{"email": email, "client_id": openai.ClientID}
	for _, key := range []string{"access_token", "refresh_token", "id_token", "client_id", "chatgpt_account_id", "chatgpt_user_id", "plan_type", "organization_id"} {
		if value, ok := in[key].(string); ok && strings.TrimSpace(value) != "" {
			out[key] = value
		}
	}
	if guardText(out["chatgpt_account_id"]) == "" {
		for _, alias := range []string{"account_id", "workspace_id"} {
			if value, ok := in[alias].(string); ok && strings.TrimSpace(value) != "" {
				out["chatgpt_account_id"] = strings.TrimSpace(value)
				break
			}
		}
	}
	for _, tokenKey := range []string{"id_token", "access_token"} {
		claims, err := openai.DecodeIDToken(guardText(out[tokenKey]))
		if err != nil {
			continue
		}
		info := claims.GetUserInfo()
		if info.Email != "" && !strings.EqualFold(info.Email, email) {
			return nil, errors.New("登录返回的邮箱与凭证不一致，未保存账号")
		}
		for key, value := range map[string]string{"chatgpt_account_id": info.ChatGPTAccountID,
			"chatgpt_user_id": info.ChatGPTUserID, "plan_type": info.PlanType, "organization_id": info.OrganizationID} {
			if value != "" {
				if previous := guardText(out[key]); previous != "" && previous != value && (key == "chatgpt_account_id" || key == "chatgpt_user_id") {
					return nil, errors.New("登录返回的身份信息不一致，未保存账号")
				}
				out[key] = value
			}
		}
		if tokenKey == "access_token" && claims.Exp > 0 {
			out["expires_at"] = time.Unix(claims.Exp, 0).UTC().Format(time.RFC3339)
		}
	}
	if expires := (&Account{Credentials: in}).GetCredentialAsTime("expires_at"); expires != nil {
		out["expires_at"] = expires.UTC().Format(time.RFC3339)
	}
	return out, nil
}

func validateCredentialLoginIdentity(account *Account, credential map[string]any) error {
	for _, key := range []string{"chatgpt_account_id", "chatgpt_user_id", "client_id"} {
		previous, current := credentialLoginIdentity(account, key), guardText(credential[key])
		if previous != "" && current != "" && previous != current {
			return errors.New("登录身份或 OAuth 客户端与已有账号不一致，请到账号管理中重新授权")
		}
	}
	return nil
}

func credentialLoginIdentity(account *Account, key string) string {
	if value := account.GetCredential(key); value != "" {
		return value
	}
	if key == "chatgpt_account_id" {
		for _, alias := range []string{"account_id", "workspace_id"} {
			if value := account.GetCredential(alias); value != "" {
				return value
			}
		}
	}
	for _, token := range []string{"id_token", "access_token"} {
		claims, err := openai.DecodeIDToken(account.GetCredential(token))
		if err != nil {
			continue
		}
		info := claims.GetUserInfo()
		if key == "chatgpt_account_id" && info.ChatGPTAccountID != "" {
			return info.ChatGPTAccountID
		}
		if key == "chatgpt_user_id" && info.ChatGPTUserID != "" {
			return info.ChatGPTUserID
		}
	}
	return ""
}
