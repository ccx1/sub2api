package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

type astraSchedulingProxyRequest struct {
	model   string
	allowed bool
}

type astraSchedulingProxyKey struct{}
type astraBorrowingRequiredKey struct{}

func WithAstraBorrowingRequired(ctx context.Context) context.Context {
	return context.WithValue(ctx, astraBorrowingRequiredKey{}, true)
}

func AstraBorrowingRequiredFromContext(ctx context.Context) bool {
	required, _ := ctx.Value(astraBorrowingRequiredKey{}).(bool)
	return required
}

func withAstraSchedulingProxyRequest(ctx context.Context, model string, allowed bool) context.Context {
	if previous, ok := ctx.Value(astraSchedulingProxyKey{}).(astraSchedulingProxyRequest); ok && !previous.allowed {
		allowed = false
	}
	return context.WithValue(ctx, astraSchedulingProxyKey{}, astraSchedulingProxyRequest{model: strings.TrimSpace(model), allowed: allowed})
}

func (s *OpenAIGatewayService) resolveSelectedOpenAIProxy(ctx context.Context, account *Account) error {
	if account == nil {
		return nil
	}
	account.astraBorrowingRequired = false
	request, _ := ctx.Value(astraSchedulingProxyKey{}).(astraSchedulingProxyRequest)
	if s.astraSchedulingUsesBorrowedProxy(ctx, account, request) {
		// 这里只延迟目标出口选择；最终 HTTP/WS 必须取得来源租约，不能按空代理直连。
		account.astraBorrowingRequired = true
		account.ProxyID, account.Proxy, account.fixedProxyOrigin = nil, nil, nil
		account.randomProxyDirectResolved = false
		return nil
	}
	return ResolveRandomProxyFromSource(ctx, account, s.accountRepo)
}

func (s *OpenAIGatewayService) astraSchedulingUsesBorrowedProxy(ctx context.Context, account *Account, request astraSchedulingProxyRequest) bool {
	if openAICPSUsesRawResponses(ctx, account) {
		request.allowed = true
	}
	if !openAICPSAllowsRequestTickets(account) {
		return false
	}
	if !request.allowed || request.model == "" || s == nil || s.cfg == nil || account == nil || !account.IsRandomProxy() || !account.IsOpenAIOAuthLike() || account.ParentAccountID != nil || account.Status != StatusActive {
		return false
	}
	if account.ExpiresAt != nil && !time.Now().Before(*account.ExpiresAt) {
		return false
	}
	if account.IsOpenAIPassthroughEnabled() || account.IsOpenAIAgentIdentity() || account.IsOpenAIPersonalAccessToken() || accountHasPrismBrowser(account) || account.IsExcelBPSEnabledForModel(request.model) {
		return false
	}
	model := request.model
	if !account.IsOpenAICPSModeEnabled() {
		model = resolveOpenAIAccountUpstreamModelForRequest(account, model, false)
	}
	if model != "gpt-6-astra" {
		return false
	}
	settings := s.cfg.AstraRouting(ctx)
	pool := settings.CookiePool
	return settings.SelectionError == "" && pool.Enabled && pool.RotateNodes && pool.IPAffinity && slices.Contains(pool.TargetAccountIDs, account.ID) && !slices.Contains(pool.SourceAccountIDs, account.ID)
}

func astraBorrowingForwardContext(ctx context.Context, account *Account) context.Context {
	if account != nil && account.astraBorrowingRequired {
		return WithAstraBorrowingRequired(ctx)
	}
	return ctx
}

func (s *OpenAIGatewayService) validateAstraSchedulingWSProxy(ctx context.Context, account *Account, anchor *codexWSAnchorTurn) error {
	if !AstraBorrowingRequiredFromContext(ctx) {
		return ValidateRandomProxyForReuse(ctx, account, s.accountRepo)
	}
	if anchor == nil || anchor.cookie == "" {
		return errors.New("astra_ws_anchor_required")
	}
	validator, ok := s.httpUpstream.(AstraPinnedRouteValidator)
	if !ok {
		return ErrAstraProxyUnavailable
	}
	return validator.ValidateAstraGatewayPinnedRoute(ctx, AstraPinnedRoute{AccountID: account.ID, Cookie: anchor.cookie, ProxyURL: anchor.proxyURL})
}
