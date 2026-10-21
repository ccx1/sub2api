package openaiauth

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

// OAuth 公共参数（对齐 customer_recovery.py 顶部常量）。
// 这些是官方公开 client 参数，可能随上游变化，集中于此便于维护。
const (
	authOrigin    = "https://auth.openai.com"
	oauthClient   = "app_EMoamEEZ73f0CkXaXp7hrann"
	oauthCallback = "http://localhost:1455/auth/callback"
)

// LoginError 携带稳定的错误码，便于上层区分「凭据错误 / 需人工介入 / 临时失败」。
type LoginError struct{ Code string }

func (e *LoginError) Error() string { return e.Code }

func loginErr(code string) *LoginError { return &LoginError{Code: code} }

// pkceChallenge 由 verifier 生成 S256 challenge。
func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// authorizeURL 在重登时绑定原空间；首次登录由授权响应确定空间。
func authorizeURL(workspaceID, state, verifier string) string {
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", oauthClient)
	q.Set("redirect_uri", oauthCallback)
	q.Set("scope", "openid profile email offline_access")
	q.Set("code_challenge", pkceChallenge(verifier))
	q.Set("code_challenge_method", "S256")
	q.Set("state", state)
	q.Set("prompt", "login")
	q.Set("id_token_add_organizations", "true")
	q.Set("codex_cli_simplified_flow", "true")
	if workspaceID != "" {
		q.Set("allowed_workspace_id", workspaceID)
	}
	return authOrigin + "/oauth/authorize?" + q.Encode()
}

// jwtClaims 解出 JWT 的 payload（不校验签名，仅用于读取 workspace / email）。
func jwtClaims(token string) (map[string]any, error) {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return nil, errors.New("invalid token document")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		// 兼容带 padding 的情况
		raw, err = base64.StdEncoding.DecodeString(parts[1])
		if err != nil {
			return nil, errors.New("invalid token document")
		}
	}
	var claims map[string]any
	if err := json.Unmarshal(raw, &claims); err != nil {
		return nil, errors.New("invalid token document")
	}
	return claims, nil
}

// workspaceFromCredentials 复刻 customer_recovery.workspace：
// 优先取 chatgpt_account_id / account_id，回退到 access_token 的 auth claim。
func workspaceFromCredentials(creds map[string]string) (string, error) {
	if v := strings.TrimSpace(creds["chatgpt_account_id"]); v != "" {
		return v, nil
	}
	if v := strings.TrimSpace(creds["account_id"]); v != "" {
		return v, nil
	}
	claims, err := jwtClaims(creds["access_token"])
	if err != nil {
		return "", errors.New("original workspace is missing")
	}
	if auth, ok := claims["https://api.openai.com/auth"].(map[string]any); ok {
		if v, ok := auth["chatgpt_account_id"].(string); ok && v != "" {
			return v, nil
		}
	}
	return "", errors.New("original workspace is missing")
}

// firstLoginWorkspace 只选择唯一或明确默认空间，多空间没有默认值时交给人工授权。
func firstLoginWorkspace(data map[string]any, session string) (string, error) {
	for _, obj := range workspaceContainers(data) {
		if _, ok := obj["workspaces"]; ok {
			return workspaceFromAuthData(obj)
		}
	}
	if session == "" {
		return "", loginErr("workspace_selection_required")
	}
	obj, err := authSessionPayload(session)
	if err != nil {
		return "", err
	}
	for _, container := range workspaceContainers(obj) {
		if _, ok := container["workspaces"]; ok {
			return workspaceFromAuthData(container)
		}
	}
	return "", loginErr("workspace_selection_required")
}

func workspaceContainers(data map[string]any) []map[string]any {
	containers := []map[string]any{data}
	for _, key := range []string{"data", "payload", "page", "oai-client-auth-session"} {
		if obj, ok := data[key].(map[string]any); ok {
			containers = append(containers, obj)
			for _, nestedKey := range []string{"payload", "oai-client-auth-session"} {
				if nested, ok := obj[nestedKey].(map[string]any); ok {
					containers = append(containers, nested)
				}
			}
		}
	}
	return containers
}

// oai-client-auth-session 的首段为 base64 JSON，后续段由授权服务签名。
// 它只用于选择授权服务随后校验的 workspace，不作为账号身份或权限凭据。
func authSessionPayload(session string) (map[string]any, error) {
	if len(session) > 32<<10 {
		return nil, loginErr("invalid_auth_session")
	}
	encoded, err := url.PathUnescape(strings.Trim(session, `"`))
	if err != nil {
		return nil, loginErr("invalid_auth_session")
	}
	segment := strings.SplitN(encoded, ".", 2)[0]
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(segment, "="))
	if err != nil {
		return nil, loginErr("invalid_auth_session")
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil || obj == nil {
		return nil, loginErr("invalid_auth_session")
	}
	return obj, nil
}

func workspaceFromAuthData(data map[string]any) (string, error) {
	list, ok := data["workspaces"].([]any)
	if !ok || len(list) == 0 || len(list) > 100 {
		return "", loginErr("workspace_selection_required")
	}
	ids, defaults := make(map[string]bool), make(map[string]bool)
	for _, value := range list {
		obj, ok := value.(map[string]any)
		if !ok {
			return "", loginErr("invalid_auth_session")
		}
		id, err := authWorkspaceID(obj)
		if err != nil {
			return "", err
		}
		ids[id] = true
		if flag, exists := obj["is_default"]; exists {
			isDefault, ok := flag.(bool)
			if !ok {
				return "", loginErr("invalid_auth_session")
			}
			if isDefault {
				defaults[id] = true
			}
		}
	}
	if value, exists := data["default_workspace_id"]; exists {
		id, ok := value.(string)
		if !ok || !ids[id] {
			return "", loginErr("invalid_auth_session")
		}
		defaults[id] = true
	}
	if len(defaults) == 1 {
		for id := range defaults {
			return id, nil
		}
	}
	if len(defaults) == 0 && len(ids) == 1 {
		for id := range ids {
			return id, nil
		}
	}
	return "", loginErr("workspace_selection_required")
}

func authWorkspaceID(obj map[string]any) (string, error) {
	id := strings.TrimSpace(firstStr(obj["id"], obj["workspace_id"]))
	if !factorIDRe.MatchString(id) {
		return "", loginErr("invalid_auth_session")
	}
	for _, key := range []string{"id", "workspace_id"} {
		if explicit, exists := obj[key]; exists {
			other, ok := explicit.(string)
			if !ok || strings.TrimSpace(other) != id {
				return "", loginErr("invalid_auth_session")
			}
		}
	}
	return id, nil
}
