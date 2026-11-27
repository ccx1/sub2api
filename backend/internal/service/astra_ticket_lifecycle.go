package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

// 与 Ranxi 保持相同的采集/业务分界，分组解析仍由本地设置服务负责。
type AstraTicketLifecycle interface {
	UnifiedAstraTicketsEnabled(context.Context) bool
	PrepareStoredAstraSources(context.Context) error
	VerifyStoredAstraTarget(context.Context, int64) error
	ApplyStoredAstraTarget(context.Context, http.Header, int64, string) (string, func(), error)
	StoredAstraSnapshot(context.Context) AstraGatewayRuntime
}

type astraTicketMaterial struct {
	SourceAccountID int64          `json:"source_account_id,omitempty"`
	SelectionKey    string         `json:"selection_key"`
	ProxyID         int64          `json:"proxy_id,omitempty"`
	ProxyURL        string         `json:"proxy_url,omitempty"`
	Cookies         []*http.Cookie `json:"cookies"`
	Headers         http.Header    `json:"headers"`
	ExpiresAt       time.Time      `json:"expires_at"`
}

func cloneAstraTicketMaterial(value *astraTicketMaterial) *astraTicketMaterial {
	if value == nil {
		return nil
	}
	copy := *value
	copy.Headers = value.Headers.Clone()
	copy.Cookies = nil
	for _, cookie := range value.Cookies {
		if cookie != nil {
			item := *cookie
			copy.Cookies = append(copy.Cookies, &item)
		}
	}
	return &copy
}

func (s *OpenAIGatewayService) UnifiedAstraTicketsEnabled(ctx context.Context) bool {
	if s == nil || s.cfg == nil || s.accountRepo == nil {
		return false
	}
	cfg := s.openAICodexTicketConfigContext(ctx)
	return cfg.Enabled && cfg.TargetLength == 780 && !config.CodexTicketUsesCookies(cfg) && codexTicketConfigGatesModel(cfg, OpenAICodexStateProbeDefaultModel) &&
		s.cfg.AstraRouting(ctx).SelectionError == "" && s.cfg.AstraRouting(ctx).CookiePool.Enabled
}

func (s *OpenAIGatewayService) astraSelectionKey(ctx context.Context) string {
	raw, _ := json.Marshal(s.cfg.AstraRouting(ctx).CookiePool)
	return openAICodexTicketEgress(string(raw))
}

func (s *OpenAIGatewayService) astraTicketAccount(ctx context.Context, id int64) (*Account, error) {
	a, err := s.accountRepo.GetByID(ctx, id)
	if err != nil || a == nil || !isOpenAICodexTicketAccount(a) || !OpenAICodexTicketAccountEnabled(a) ||
		!a.IsActive() || a.ParentAccountID != nil || a.IsInDailyCooldown(time.Now()) ||
		a.ExpiresAt != nil && !time.Now().Before(*a.ExpiresAt) {
		return nil, errors.New("account_unavailable")
	}
	return a, nil
}

func (s *OpenAIGatewayService) storedAstraTicket(ctx context.Context, a *Account) *openAICodexTicket {
	cfg := s.openAICodexTicketConfigForAccount(ctx, a)
	ticket := s.lookupOpenAICodexTicketForUse(a, OpenAICodexStateProbeDefaultModel, cfg)
	if ticket == nil || ticket.Astra == nil || !ticket.valid(time.Now(), 780) ||
		ticket.Astra.SelectionKey != s.astraSelectionKey(ctx) || !ticket.usable(time.Now(), a, cfg) {
		return nil
	}
	source := a
	if id := ticket.Astra.SourceAccountID; id > 0 {
		if !containsAstraAccount(s.cfg.AstraRouting(ctx).CookiePool.SourceAccountIDs, id) {
			return nil
		}
		var err error
		source, err = s.astraTicketAccount(ctx, id)
		if err != nil || ValidateExclusiveAstraDonor(ctx, s.accountRepo, source) != nil {
			return nil
		}
	}
	if _, err := s.restoreAstraTicketProxy(ctx, source, ticket.Astra, 0); err != nil {
		return nil
	}
	return ticket
}

func (s *OpenAIGatewayService) PrepareStoredAstraSources(ctx context.Context) error {
	if !s.UnifiedAstraTicketsEnabled(ctx) {
		return errors.New("cookie_pool_disabled")
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	for _, id := range s.cfg.AstraRouting(ctx).CookiePool.SourceAccountIDs {
		a, err := s.astraTicketAccount(ctx, id)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || ValidateExclusiveAstraDonor(ctx, s.accountRepo, a) != nil {
			continue
		}
		if s.storedAstraTicket(ctx, a) == nil {
			s.harvestVerifiedOpenAICodexTicket(ctx, a, OpenAICodexStateProbeDefaultModel)
		}
		if s.storedAstraTicket(ctx, a) != nil {
			return nil
		}
	}
	return errors.New("no_qualified_source_route")
}

func (s *OpenAIGatewayService) VerifyStoredAstraTarget(ctx context.Context, id int64) error {
	if !s.UnifiedAstraTicketsEnabled(ctx) || !slices.Contains(s.cfg.AstraRouting(ctx).CookiePool.TargetAccountIDs, id) {
		return errors.New("configuration_changed")
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	a, err := s.astraTicketAccount(ctx, id)
	if err != nil {
		return err
	}
	if s.storedAstraTicket(ctx, a) != nil {
		return nil
	}
	if err := s.PrepareStoredAstraSources(ctx); err != nil {
		return err
	}
	s.harvestVerifiedOpenAICodexTicket(ctx, a, OpenAICodexStateProbeDefaultModel)
	if s.storedAstraTicket(ctx, a) == nil {
		return errors.New("target_probe_failed")
	}
	return nil
}

func (m *astraTicketMaterial) apply(h http.Header, session string) {
	for name, values := range m.Headers {
		h[name] = slices.Clone(values)
	}
	h.Set("session_id", session)
	h.Del("Cookie")
	req := &http.Request{Header: h}
	for _, cookie := range m.Cookies {
		req.AddCookie(cookie)
	}
}

func (m *astraTicketMaterial) matches(h http.Header) bool {
	actual := (&http.Request{Header: h}).Cookies()
	if len(actual) != len(m.Cookies) {
		return false
	}
	for _, expected := range m.Cookies {
		found := false
		for _, cookie := range actual {
			found = found || cookie.Name == expected.Name && cookie.Value == expected.Value
		}
		if !found {
			return false
		}
	}
	return true
}

var _ AstraTicketLifecycle = (*OpenAIGatewayService)(nil)
