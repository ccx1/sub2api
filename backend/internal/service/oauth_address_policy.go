package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type storedOAuthAddress struct {
	URL     string                `json:"url"`
	History []OAuthAddressHistory `json:"history"`
}

type cachedOAuthAddress struct {
	storedOAuthAddress
	expiresAt time.Time
}

func oauthAddressUnavailable() *infraerrors.ApplicationError {
	return infraerrors.ServiceUnavailable("OAUTH_ADDRESS_UNAVAILABLE", "OAuth 地址策略暂时不可用")
}

// 调用方持锁，读取异常时不能伪装成默认值，避免意外绕过已保存的出站策略。
func (s *SettingService) readOAuthAddress(ctx context.Context, key string) (storedOAuthAddress, error) {
	stored := storedOAuthAddress{History: []OAuthAddressHistory{}}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyOAuthAddressPrefix+key)
	if errors.Is(err, ErrSettingNotFound) || err == nil && raw == "" {
		return stored, nil
	}
	if err != nil {
		return stored, oauthAddressUnavailable().WithCause(err)
	}
	if !strings.HasPrefix(strings.TrimSpace(raw), "{") || json.Unmarshal([]byte(raw), &stored) != nil {
		return stored, fmt.Errorf("invalid stored OAuth address policy for %s", key)
	}
	if err := s.validateOAuthAddress(key, stored.URL); err != nil {
		return stored, err
	}
	if stored.History == nil {
		stored.History = []OAuthAddressHistory{}
	}
	return stored, nil
}

func oauthAddressView(endpoint OAuthAddressEndpoint, stored storedOAuthAddress) OAuthAddressEndpoint {
	endpoint.Configured = stored.URL != ""
	if endpoint.Configured {
		endpoint.CurrentURL = stored.URL
	}
	endpoint.History = slices.Clone(stored.History)
	return endpoint
}

func (s *SettingService) cacheOAuthAddress(key string, stored storedOAuthAddress) {
	if s.oauthAddressCache == nil {
		s.oauthAddressCache = make(map[string]cachedOAuthAddress)
	}
	s.oauthAddressCache[key] = cachedOAuthAddress{storedOAuthAddress: stored, expiresAt: time.Now().Add(15 * time.Second)}
}

func (s *SettingService) GetOAuthAddressPolicy(ctx context.Context) (OAuthAddressPolicy, error) {
	policy := OAuthAddressPolicy{Endpoints: []OAuthAddressEndpoint{}}
	if s == nil || s.settingRepo == nil {
		return policy, oauthAddressUnavailable()
	}
	s.oauthAddressMu.Lock()
	defer s.oauthAddressMu.Unlock()
	for _, entry := range oauthAddressCatalog() {
		endpoint, err := s.oauthAddressDefinition(ctx, entry.Key)
		if err != nil {
			return policy, err
		}
		stored, err := s.readOAuthAddress(ctx, entry.Key)
		if err != nil {
			return policy, err
		}
		s.cacheOAuthAddress(entry.Key, stored)
		policy.Endpoints = append(policy.Endpoints, oauthAddressView(endpoint, stored))
	}
	return policy, nil
}

func recordOAuthAddress(history []OAuthAddressHistory, address, now string) []OAuthAddressHistory {
	result := []OAuthAddressHistory{{URL: address, UsedAt: now}}
	for _, entry := range history {
		if entry.URL != address {
			result = append(result, entry)
		}
	}
	return result
}

func (s *SettingService) UpdateOAuthAddress(ctx context.Context, key, address string) (OAuthAddressEndpoint, error) {
	endpoint, err := s.oauthAddressDefinition(ctx, key)
	if err != nil {
		return endpoint, err
	}
	address = strings.TrimSpace(address)
	if err := s.validateOAuthAddress(key, address); err != nil {
		return endpoint, err
	}
	if s == nil || s.settingRepo == nil {
		return endpoint, oauthAddressUnavailable()
	}
	s.oauthAddressMu.Lock()
	defer s.oauthAddressMu.Unlock()
	stored, err := s.readOAuthAddress(ctx, key)
	if err != nil {
		return endpoint, err
	}
	if stored.URL == address {
		s.cacheOAuthAddress(key, stored)
		return oauthAddressView(endpoint, stored), nil
	}
	previous := oauthAddressView(endpoint, stored).CurrentURL
	stored.URL = address
	current := oauthAddressView(endpoint, stored).CurrentURL
	now := time.Now().UTC().Format(time.RFC3339Nano)
	stored.History = recordOAuthAddress(stored.History, previous, now)
	stored.History = recordOAuthAddress(stored.History, current, now)
	raw, err := json.Marshal(stored)
	if err != nil {
		return endpoint, err
	}
	if err := s.settingRepo.SetMultiple(ctx, map[string]string{SettingKeyOAuthAddressPrefix + key: string(raw)}); err != nil {
		return endpoint, err
	}
	s.cacheOAuthAddress(key, stored)
	return oauthAddressView(endpoint, stored), nil
}

// 空覆盖保留调用方原来的平台/账号路由；缓存隔离在当前服务实例内。
func (s *SettingService) ResolveOAuthAddress(ctx context.Context, key, fallback string) (string, error) {
	if s == nil || s.settingRepo == nil {
		return fallback, nil
	}
	s.oauthAddressMu.Lock()
	defer s.oauthAddressMu.Unlock()
	cached, ok := s.oauthAddressCache[key]
	if !ok || !time.Now().Before(cached.expiresAt) {
		dbCtx, cancel := context.WithTimeout(ctx, gatewayForwardingDBTimeout)
		defer cancel()
		stored, err := s.readOAuthAddress(dbCtx, key)
		if err != nil {
			return "", err
		}
		s.cacheOAuthAddress(key, stored)
		cached = s.oauthAddressCache[key]
	}
	if cached.URL != "" {
		return cached.URL, nil
	}
	return fallback, nil
}
