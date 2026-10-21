package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

const excelAccessTokenRejectedKey = "_access_token_rejected"

func excelGrantString(values map[string]any, key string) string {
	value, _ := values[key].(string)
	return strings.TrimSpace(value)
}

func (s *OpenAIExcelOAuthService) resolveProxy(ctx context.Context, account *Account) (string, error) {
	request := *account
	if err := ResolveRandomProxyFromSource(ctx, &request, s.accounts); err != nil {
		_ = DisableRandomProxyAccountOnUnavailable(ctx, &request, s.accounts, err)
		return "", err
	}
	if request.ProxyID == nil {
		return "", nil
	}
	if request.Proxy == nil || request.Proxy.ID != *request.ProxyID {
		if s.oauth == nil || s.oauth.proxyRepo == nil {
			return "", errors.New("Excel authorization proxy is unavailable")
		}
		proxy, err := s.oauth.proxyRepo.GetByID(ctx, *request.ProxyID)
		if err != nil {
			return "", err
		}
		request.Proxy = proxy
	}
	if request.Proxy == nil || !request.Proxy.IsActive() || request.Proxy.IsExpired(time.Now()) {
		return "", ErrRandomProxyUnavailable
	}
	return request.Proxy.URL(), nil
}

// 绑定稳定账号身份，主 Codex 的 AT/RT 正常轮换不使独立 Excel 授权失效。
func OpenAIExcelAccountBinding(account *Account) string {
	if account == nil {
		return ""
	}
	values := []string{account.Platform, account.Type, account.GetCredential("client_id"), account.GetCredential("chatgpt_account_id"), account.GetCredential("chatgpt_user_id"), strings.ToLower(account.GetCredential("email"))}
	raw, _ := json.Marshal(values)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func excelGrantTokenInfo(credentials map[string]any, allowExpired bool) (*OpenAITokenInfo, error) {
	if excelGrantString(credentials, "client_id") != openai.ExcelClientID || excelGrantString(credentials, "refresh_token") == "" {
		return nil, errors.New("Excel client and refresh token are required")
	}
	access := excelGrantString(credentials, "access_token")
	parts := strings.Split(access, ".")
	if len(parts) != 3 {
		return nil, errors.New("invalid Excel access token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	var client struct {
		ClientID string `json:"client_id"`
		AZP      string `json:"azp"`
	}
	if err != nil || json.Unmarshal(payload, &client) != nil || (client.ClientID != "" && client.ClientID != openai.ExcelClientID) || (client.AZP != "" && client.AZP != openai.ExcelClientID) || (client.ClientID == "" && client.AZP == "") {
		return nil, errors.New("Excel access token client mismatch")
	}
	claims, err := openai.DecodeIDToken(access)
	if err != nil || claims.Exp <= 0 || (!allowExpired && claims.Exp <= time.Now().Unix()) || claims.OpenAIAuth == nil || claims.OpenAIAuth.ChatGPTAccountID == "" {
		return nil, errors.New("Excel access token identity or expiry is missing")
	}
	info := &OpenAITokenInfo{AccessToken: access, RefreshToken: excelGrantString(credentials, "refresh_token"), ClientID: openai.ExcelClientID, ExpiresAt: claims.Exp,
		ChatGPTAccountID: claims.OpenAIAuth.ChatGPTAccountID, ChatGPTUserID: claims.OpenAIAuth.ChatGPTUserID, Email: claims.Email}
	if info.ChatGPTUserID == "" {
		info.ChatGPTUserID = claims.OpenAIAuth.UserID
	}
	if info.ChatGPTUserID == "" {
		return nil, errors.New("Excel user identity is missing")
	}
	if id := excelGrantString(credentials, "id_token"); id != "" {
		identity, err := openai.DecodeIDToken(id)
		if err != nil || !excelGrantAudience(identity.Aud) {
			return nil, errors.New("Excel identity token client mismatch")
		}
		info.IDToken, info.Email = id, identity.Email
	}
	return info, nil
}

func excelGrantAudience(audiences []string) bool {
	for _, value := range audiences {
		if value == openai.ExcelClientID {
			return true
		}
	}
	return false
}

// JWT 声明仅核对导入/已认证回调的一致性，不替代上游签名验证。
func validateExcelGrant(account *Account, credentials map[string]any, allowExpired bool) (*OpenAITokenInfo, error) {
	if account == nil || account.Platform != PlatformOpenAI || account.Type != AccountTypeOAuth {
		return nil, errors.New("Excel authorization requires an OpenAI OAuth account")
	}
	info, err := excelGrantTokenInfo(credentials, allowExpired)
	if err != nil {
		return nil, err
	}
	expectedAccount, expectedUser := account.GetCredential("chatgpt_account_id"), account.GetCredential("chatgpt_user_id")
	if expectedAccount == "" || info.ChatGPTAccountID != expectedAccount || (expectedUser != "" && info.ChatGPTUserID != expectedUser) {
		return nil, errors.New("Excel authorization does not match the account workspace or user")
	}
	if email := account.GetCredential("email"); email != "" && info.Email != "" && !strings.EqualFold(email, info.Email) {
		return nil, errors.New("Excel authorization does not match the account identity")
	}
	for key, actual := range map[string]string{"chatgpt_account_id": info.ChatGPTAccountID, "chatgpt_user_id": info.ChatGPTUserID} {
		if supplied := excelGrantString(credentials, key); supplied != "" && supplied != actual {
			return nil, errors.New("Excel credential identity is inconsistent")
		}
	}
	return info, nil
}
