package service

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

type astraTicketSeed struct {
	account   *Account
	ticket    *openAICodexTicket
	proxy     *Proxy
	selection string
}

type astraTicketSeedKey struct{}

func (s *OpenAIGatewayService) storedAstraSeed(ctx context.Context, target *Account) *astraTicketSeed {
	if !s.UnifiedAstraTicketsEnabled(ctx) || !containsAstraAccount(s.cfg.AstraRouting(ctx).CookiePool.TargetAccountIDs, target.ID) {
		return nil
	}
	for _, id := range s.cfg.AstraRouting(ctx).CookiePool.SourceAccountIDs {
		key := astraSeedCooldownKey{target.ID, id, s.astraSelectionKey(ctx)}
		if until, ok := s.astraSeedCooldown.Load(key); ok {
			if deadline, valid := until.(time.Time); valid && time.Now().Before(deadline) {
				continue
			}
			s.astraSeedCooldown.Delete(key)
		}
		if id == target.ID || ctx.Err() != nil {
			continue
		}
		a, err := s.astraTicketAccount(ctx, id)
		if err != nil || ValidateExclusiveAstraDonor(ctx, s.accountRepo, a) != nil {
			continue
		}
		ticket := s.storedAstraTicket(ctx, a)
		if ticket == nil || time.Until(ticket.hardExpiresAt()) <= 30*time.Second {
			continue
		}
		proxy, err := s.restoreAstraTicketProxy(ctx, a, ticket.Astra, target.ID)
		if err == nil {
			return &astraTicketSeed{account: a, ticket: codexTicketLeaf(ticket), proxy: proxy, selection: s.astraSelectionKey(ctx)}
		}
	}
	return nil
}

type AstraStoredProxyResolver interface {
	RestoreAstraSourceProxy(context.Context, int64, int64, int64, string) (*Proxy, error)
}

func (s *OpenAIGatewayService) restoreAstraTicketProxy(ctx context.Context, source *Account, material *astraTicketMaterial, borrower int64) (*Proxy, error) {
	if source.IsRandomProxy() {
		resolver, ok := s.accountRepo.(AstraStoredProxyResolver)
		if !ok {
			return nil, ErrAstraProxyUnavailable
		}
		return resolver.RestoreAstraSourceProxy(ctx, source.ID, borrower, material.ProxyID, openAICodexTicketEgress(material.ProxyURL))
	}
	if material.ProxyID > 0 {
		loader, ok := s.accountRepo.(codexTicketProxyLoader)
		if !ok {
			return nil, ErrAstraProxyUnavailable
		}
		proxy, err := loader.GetCodexTicketProxy(ctx, material.ProxyID)
		if err != nil || !codexTicketProxyAvailable(proxy) || proxy.URL() != material.ProxyURL {
			return nil, ErrAstraProxyLeaseChanged
		}
		return proxy, nil
	}
	policy, err := s.codexTicketProxyPolicy(ctx, source)
	if err != nil || policy.url != material.ProxyURL {
		return nil, ErrAstraProxyLeaseChanged
	}
	if material.ProxyURL == "" {
		return nil, nil
	}
	// 非托管原始代理只有仍被管理员明确配置时才允许复用。
	return nil, nil
}

func containsAstraAccount(ids []int64, id int64) bool {
	for _, value := range ids {
		if value == id {
			return true
		}
	}
	return false
}

func (s *OpenAIGatewayService) astraCollectionCurrent(ctx context.Context, input openAICodexTicketProbeInput) bool {
	if input.AstraSelection == "" {
		return true
	}
	if !s.UnifiedAstraTicketsEnabled(ctx) || input.AstraSelection != s.astraSelectionKey(ctx) {
		return false
	}
	if seed := input.AstraSeed; seed != nil {
		source, err := s.astraTicketAccount(ctx, seed.account.ID)
		if err != nil || ValidateExclusiveAstraDonor(ctx, s.accountRepo, source) != nil ||
			s.storedAstraTicket(ctx, source) == nil {
			return false
		}
		_, err = s.restoreAstraTicketProxy(ctx, source, seed.ticket.Astra, 0)
		return err == nil
	}
	return containsAstraAccount(s.cfg.AstraRouting(ctx).CookiePool.SourceAccountIDs, input.Account.ID) ||
		containsAstraAccount(s.cfg.AstraRouting(ctx).CookiePool.TargetAccountIDs, input.Account.ID)
}

func (s *OpenAIGatewayService) captureAstraTicketMaterial(ctx context.Context, input openAICodexTicketProbeInput, ticket *openAICodexTicket) error {
	if input.AstraSelection == "" {
		return nil
	}
	if !s.astraCollectionCurrent(ctx, input) {
		return errOpenAICodexTicketControlsChanged
	}
	cookies, _, expires := snapshotCodexTicketCookieLifetime(input.CookieJar, probeCookieTTL(input))
	var route, loadBalancer bool
	var routeCookies []*http.Cookie
	for _, cookie := range cookies {
		if cookie == nil || cookie.Name != "__oailb" && cookie.Name != "__cflb" {
			continue
		}
		if cookie == nil || !cookie.Secure || cookie.Domain != "" && strings.TrimPrefix(cookie.Domain, ".") != "chatgpt.com" {
			return errors.New("route_cookie_invalid")
		}
		route = route || cookie.Name == "__oailb"
		loadBalancer = loadBalancer || cookie.Name == "__cflb"
		routeCookies = append(routeCookies, cookie)
	}
	if !route || !loadBalancer || !expires.After(time.Now()) {
		return errors.New("route_cookie_missing")
	}
	material := &astraTicketMaterial{SelectionKey: input.AstraSelection, Cookies: routeCookies,
		ProxyURL: input.ProxyURL, ExpiresAt: earlierCodexTicketExpiry(ticket.ExpiresAt, expires), Headers: http.Header{}}
	if input.HarvestProxy != nil {
		material.ProxyID = input.HarvestProxy.proxyID
	}
	if input.AstraSeed != nil {
		material.SourceAccountID = input.AstraSeed.account.ID
	}
	if input.AstraHeaders != nil {
		for _, name := range []string{"User-Agent", "Originator", "Version", "Openai-Beta", "X-Codex-Installation-Id"} {
			if value := input.AstraHeaders.Get(name); value != "" {
				material.Headers.Set(name, value)
			}
		}
	}
	ticket.Astra = material
	return nil
}
