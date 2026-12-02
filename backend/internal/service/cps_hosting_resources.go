package service

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type cpsHostingGroup struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
}

type cpsHostingAccount struct {
	ID                 string            `json:"id"`
	Name               string            `json:"name"`
	Provider           string            `json:"provider"`
	Email              string            `json:"email"`
	AccountID          string            `json:"accountId"`
	UserID             string            `json:"userId"`
	Status             string            `json:"status"`
	AuthenticationKind string            `json:"authenticationKind"`
	PlanType           string            `json:"planType"`
	UpdatedAt          string            `json:"updatedAt"`
	Enabled            bool              `json:"enabled"`
	Groups             []cpsHostingGroup `json:"groups"`
	Quota              json.RawMessage   `json:"quota"`
	Usage              json.RawMessage   `json:"usage"`
	Capabilities       struct {
		Quota              bool `json:"quota"`
		QuotaRefresh       bool `json:"quotaRefresh"`
		ResetCredits       bool `json:"resetCredits"`
		ConsumeResetCredit bool `json:"consumeResetCredit"`
	} `json:"capabilities"`
}

type cpsHostingPage struct {
	Total      *int `json:"total"`
	TotalPages *int `json:"totalPages"`
}

type cpsHostingAccountPage struct {
	Items []cpsHostingAccount `json:"items"`
	Page  cpsHostingPage      `json:"page"`
}

type cpsHostingKey struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	RoutingScope string            `json:"routingScope"`
	Enabled      bool              `json:"enabled"`
	Groups       []cpsHostingGroup `json:"groups"`
}

func cpsHostingID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	return strings.IndexFunc(id, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-')
	}) < 0
}

func (c *cpsHostingClient) account(ctx context.Context, id string) (*cpsHostingAccount, error) {
	if !cpsHostingID(id) {
		return nil, cpsHostingFailure("verify_owner", "binding_mismatch", "CPS 账号绑定缺失或无效")
	}
	var result struct {
		Account cpsHostingAccount `json:"account"`
	}
	if err := c.call(ctx, http.MethodGet, "/api/admin/accounts/detail?accountId="+url.QueryEscape(id), nil, &result); err != nil {
		return nil, err
	}
	if result.Account.ID != id || result.Account.Provider != PlatformOpenAI || result.Account.AuthenticationKind != "oauth" {
		return nil, cpsHostingFailure("verify_owner", "binding_mismatch", "CPS 账号身份或平台不匹配")
	}
	return &result.Account, nil
}

func (c *cpsHostingClient) accounts(ctx context.Context, groupID string) ([]cpsHostingAccount, error) {
	var accounts []cpsHostingAccount
	for page := 1; page <= 100; page++ {
		path := "/api/admin/accounts?page=" + strconv.Itoa(page) + "&pageSize=200"
		if groupID != "" {
			path += "&groupId=" + url.QueryEscape(groupID)
		} else {
			path += "&provider=openai"
		}
		var result cpsHostingAccountPage
		if err := c.call(ctx, http.MethodGet, path, nil, &result); err != nil {
			return nil, err
		}
		accounts = append(accounts, result.Items...)
		if result.Items == nil || result.Page.Total == nil || *result.Page.Total < len(accounts) {
			return nil, cpsHostingFailure("verify_owner", "invalid_response", "CPS 账号列表不完整")
		}
		if len(accounts) == *result.Page.Total {
			return accounts, nil
		}
		if len(result.Items) == 0 {
			break
		}
	}
	return nil, cpsHostingFailure("verify_owner", "invalid_response", "CPS 账号列表超出核验范围")
}

func (c *cpsHostingClient) groups(ctx context.Context, name string) ([]cpsHostingGroup, error) {
	var groups []cpsHostingGroup
	for page := 1; page <= 100; page++ {
		var result struct {
			Items []cpsHostingGroup `json:"items"`
			Page  cpsHostingPage    `json:"page"`
		}
		path := "/api/admin/account-groups?page=" + strconv.Itoa(page) + "&pageSize=200&search=" + url.QueryEscape(name)
		if err := c.call(ctx, http.MethodGet, path, nil, &result); err != nil {
			return nil, err
		}
		groups = append(groups, result.Items...)
		if result.Items == nil || result.Page.Total == nil || *result.Page.Total < len(groups) {
			break
		}
		if len(groups) == *result.Page.Total {
			return groups, nil
		}
		if len(result.Items) == 0 {
			break
		}
	}
	return nil, cpsHostingFailure("verify_owner", "invalid_response", "CPS 分组列表不完整")
}

func (c *cpsHostingClient) keys(ctx context.Context, name string) ([]cpsHostingKey, error) {
	var keys []cpsHostingKey
	cursor := ""
	for page := 0; page < 100; page++ {
		var result struct {
			Items      []cpsHostingKey `json:"items"`
			NextCursor string          `json:"nextCursor"`
			Total      *int            `json:"total"`
		}
		path := "/api/admin/client-keys?limit=200&search=" + url.QueryEscape(name)
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		if err := c.call(ctx, http.MethodGet, path, nil, &result); err != nil {
			return nil, err
		}
		keys = append(keys, result.Items...)
		if result.Items == nil || result.Total == nil || *result.Total < len(keys) {
			break
		}
		if result.NextCursor == "" && len(keys) == *result.Total {
			return keys, nil
		}
		if result.NextCursor == "" || result.NextCursor == cursor {
			break
		}
		cursor = result.NextCursor
	}
	return nil, cpsHostingFailure("verify_key", "invalid_response", "CPS 密钥列表不完整")
}

func (c *cpsHostingClient) reveal(ctx context.Context, id string) (string, error) {
	var result struct {
		ID           string `json:"id"`
		PlaintextKey string `json:"plaintextKey"`
	}
	if err := c.call(ctx, http.MethodGet, "/api/admin/client-keys/reveal?id="+url.QueryEscape(id), nil, &result); err != nil {
		return "", err
	}
	if result.ID != id || result.PlaintextKey == "" {
		return "", cpsHostingFailure("verify_key", "binding_mismatch", "CPS 返回的专属密钥身份不匹配")
	}
	return result.PlaintextKey, nil
}

func cpsHostingName(b *VM2APIAccountBinding) string { return "Sub2API CPS " + b.VMID }

func cpsHostingGroupOwned(group cpsHostingGroup, b *VM2APIAccountBinding) bool {
	return group.ID == b.ProviderState["remote_group_id"] && group.Name == cpsHostingName(b) &&
		b.ProviderState["owner_token"] != "" && group.Description == "sub2api:"+b.ProviderState["owner_token"]
}

func cpsHostingKeyScope(key cpsHostingKey, b *VM2APIAccountBinding) bool {
	return key.ID == b.KeyID && key.Name == cpsHostingName(b) && key.RoutingScope == "groups" &&
		len(key.Groups) == 1 && key.Groups[0].ID == b.ProviderState["remote_group_id"]
}

func (s *VM2APIService) cpsHostingVerifyKey(ctx context.Context, b *VM2APIAccountBinding, client *cpsHostingClient) (*cpsHostingKey, error) {
	keys, err := client.keys(ctx, cpsHostingName(b))
	if err != nil {
		return nil, err
	}
	for _, key := range keys {
		if key.ID != b.KeyID {
			continue
		}
		if !cpsHostingKeyScope(key, b) {
			break
		}
		plain, err := s.encryptor.Decrypt(b.KeyCiphertext)
		if err != nil || plain == "" {
			break
		}
		remote, err := client.reveal(ctx, key.ID)
		if err != nil {
			return nil, err
		}
		if subtle.ConstantTimeCompare([]byte(plain), []byte(remote)) == 1 {
			return &key, nil
		}
		break
	}
	return nil, cpsHostingFailure("verify_key", "binding_mismatch", "CPS 专属密钥丢失或授权范围不匹配")
}
