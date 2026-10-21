package service

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/requestcapture"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func (s *OpenAIGatewayService) buildOpenAICPSWSHeaders(
	ctx context.Context, c *gin.Context, account *Account, token string, payload []byte,
) (http.Header, *openAICodexTicketWSReceipt, error) {
	headers, err := s.buildOpenAICPSHeaders(ctx, c, account, token, payload)
	if err != nil {
		return nil, nil, err
	}
	headers.Del("Content-Encoding")
	headers.Del("Content-Length")
	// 原版 WS 把 Lite 放进当前 response.create metadata，不作为握手头发送。
	headers.Del(openAICPSResponsesLiteHeader)
	headers.Set("OpenAI-Beta", openAIWSBetaV2Value)
	if headers.Get("x-responsesapi-include-timing-metrics") == "" {
		headers.Set("x-responsesapi-include-timing-metrics", "true")
	}
	hint := "model=" + gjson.GetBytes(payload, "model").String()
	if tier := gjson.GetBytes(payload, "service_tier").String(); tier != "" {
		hint += ";tier=" + tier
	}
	headers.Set("X-Codex-Routing-Hint", hint)
	if !account.IsOpenAICPSCodexTicketEnabled() {
		return headers, nil, nil
	}
	// 用 HTTP URL 过滤 Cookie 域，再把同一份不可变注入快照带进 WS。
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, chatgptCodexURL, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header = headers
	if err = s.applyOpenAICodexTicketRequest(account, gjson.GetBytes(payload, "model").String(), req); err != nil {
		return nil, nil, err
	}
	receipt, _ := req.Context().Value(openAICodexTicketReceiptKey{}).(*openAICodexTicketReceipt)
	return req.Header, codexTicketWSReceiptFromSnapshot(receipt), nil
}

func (s *OpenAIGatewayService) dialOpenAICPSWS(
	ctx context.Context, c *gin.Context, account *Account, token string, first []byte,
) (openAIWSClientConn, http.Header, *openAICodexTicketWSReceipt, *codexWSAnchorTurn, func(), error) {
	ctx, headers, receipt, anchor, release, err := s.prepareOpenAICPSWSDial(ctx, c, account, token, first)
	if err != nil {
		return nil, nil, receipt, anchor, release, err
	}
	return s.completeOpenAICPSWSDial(ctx, account, headers, receipt, anchor, release, gjson.GetBytes(first, "model").String())
}

func (s *OpenAIGatewayService) prepareOpenAICPSWSDial(ctx context.Context, c *gin.Context, account *Account, token string, first []byte) (context.Context, http.Header, *openAICodexTicketWSReceipt, *codexWSAnchorTurn, func(), error) {
	headers, receipt, err := s.buildOpenAICPSWSHeaders(ctx, c, account, token, first)
	if err != nil {
		return ctx, nil, nil, nil, nil, err
	}
	ctx = withOpenAICodexTicketWSReuse(ctx, receipt)
	_, anchor, release, err := s.pinOpenAICPSWSRoute(ctx, account, headers, receipt, gjson.GetBytes(first, "model").String())
	if err != nil {
		return ctx, nil, receipt, anchor, release, err
	}
	if anchor != nil && anchor.cookie != "" {
		ctx = WithRegionalEgressBypass(ctx)
	}
	ctx = WithOpenAICPSCookieRepository(WithOpenAICPSCookieContext(ctx, account, receipt != nil || anchor != nil), s.accountRepo)
	if _, err = s.admitOpenAITurn(ctx, c, account, gjson.GetBytes(first, "model").String()); err != nil {
		return ctx, nil, receipt, anchor, release, err
	}
	if err = receipt.validate(time.Now()); err != nil {
		return ctx, nil, receipt, anchor, release, err
	}
	if receipt != nil && !receipt.ticket.matchesHeaders(headers) {
		return ctx, nil, receipt, anchor, release, ErrOpenAICodexTicketUnavailable
	}
	if receipt != nil && receipt.service != nil && receipt.ticket.usesCookies() {
		if err = receipt.service.validateCodexCookieProjectionProof(ctx, account, &receipt.ticket, receipt.config); err != nil {
			return ctx, nil, receipt, anchor, release, err
		}
	}
	if err = s.validateAstraSchedulingWSProxy(ctx, account, anchor); err != nil {
		return ctx, nil, receipt, anchor, release, err
	}
	if err = s.validateAstraWSHandshakeRoute(ctx, account.ID, anchor, AstraBorrowingRequiredFromContext(ctx)); err != nil {
		return ctx, nil, receipt, anchor, release, err
	}
	return ctx, headers, receipt, anchor, release, nil
}

func (s *OpenAIGatewayService) completeOpenAICPSWSDial(ctx context.Context, account *Account, headers http.Header, receipt *openAICodexTicketWSReceipt, anchor *codexWSAnchorTurn, release func(), model string) (openAIWSClientConn, http.Header, *openAICodexTicketWSReceipt, *codexWSAnchorTurn, func(), error) {
	proxy := resolveAccountProxyURL(account)
	if anchor != nil {
		proxy = anchor.proxyURL
	}
	conn, status, handshake, err := s.dialOpenAICPSWSAccountTransport(ctx, account, headers, proxy)
	receipt.observeHandshake(ctx, s, handshake)
	var body []byte
	var handshakeErr *openAIWSHandshakeError
	if errors.As(err, &handshakeErr) {
		body = handshakeErr.Body
	}
	wsURL, _ := s.buildOpenAIResponsesWSURL(account)
	requestcapture.FromContext(ctx).Handshake(account.ID, wsURL, headers, status, handshake, body, err)
	if err != nil {
		mapped := s.mapOpenAIWSPassthroughDialError(err, status, handshake)
		if ctx.Err() == nil && openAICPSOpeningRecovery(ctx, mapped) == openAICPSWSStop {
			reportRandomProxyWSFailure(ctx, account, s.accountRepo, err)
			if status > 0 && s.rateLimitService != nil {
				s.handleOpenAIAccountUpstreamError(ctx, account, status, handshake, body, model)
			}
		}
		return nil, handshake, receipt, anchor, release, mapped
	}
	if conn == nil {
		return nil, handshake, receipt, anchor, release, errors.New("CPS websocket dialer returned no connection")
	}
	return conn, handshake, receipt, anchor, release, nil
}

func (s *OpenAIGatewayService) dialOpenAICPSWSAccountTransport(
	ctx context.Context, account *Account, headers http.Header, proxy string,
) (openAIWSClientConn, int, http.Header, error) {
	wsURL, err := s.buildOpenAIResponsesWSURL(account)
	if err != nil {
		return nil, 0, nil, err
	}
	dialer := s.getOpenAIWSPassthroughDialer()
	if dialer == nil {
		return nil, 0, nil, errors.New("CPS websocket dialer is unavailable")
	}
	profile, err := resolveMode1TLSProfile(account)
	if err != nil {
		return nil, 0, nil, err
	}
	cpsProfile := resolveOpenAICPSTLSProfile(account, "ws")
	if cpsProfile != nil {
		profile = cpsProfile
	}
	if cpsProfile == nil && (s.cfg == nil || !s.cfg.Gateway.TLSFingerprint.Enabled) {
		profile = nil
	}
	dialCtx, cancel := context.WithTimeout(WithRegionalEgressBypassForAccount(ctx, account), s.openAIWSDialTimeout())
	defer cancel()
	if profile != nil {
		tlsDialer, ok := dialer.(openAIWSClientTLSDialer)
		if !ok {
			return nil, 0, nil, errors.New("CPS websocket dialer does not support the configured TLS profile")
		}
		return tlsDialer.DialWithTLS(dialCtx, wsURL, headers, proxy, profile)
	}
	return dialer.Dial(dialCtx, wsURL, headers, proxy)
}

func (s *OpenAIGatewayService) pinOpenAICPSWSRoute(
	ctx context.Context, account *Account, headers http.Header, receipt *openAICodexTicketWSReceipt, model string,
) (string, *codexWSAnchorTurn, func(), error) {
	proxy := resolveAccountProxyURL(account)
	if !account.IsOpenAICPSCodexTicketEnabled() || AstraTicketBorrowingDisabled(ctx) || model != openAICodexTicketDefaultModel {
		if AstraBorrowingRequiredFromContext(ctx) {
			return proxy, nil, nil, ErrAstraProxyUnavailable
		}
		return proxy, nil, nil, nil
	}
	pinner, ok := s.httpUpstream.(interface {
		CodexGatewayPinWSRequest(context.Context, http.Header, string, int64, int) (string, string, func(), error)
	})
	if !ok {
		if AstraBorrowingRequiredFromContext(ctx) {
			return proxy, nil, nil, ErrAstraProxyUnavailable
		}
		return proxy, nil, nil, nil
	}
	// 借用出口要求同一来源 Cookie 与出口；不能覆盖原生 Cookie 票据后继续发送。
	if receipt != nil && receipt.ticket.usesCookies() && s.cfg != nil {
		pool := s.cfg.AstraRouting(ctx).CookiePool
		if pool.Enabled && slices.Contains(pool.TargetAccountIDs, account.ID) && pool.ReplaceTicketCookieEnabled() {
			return proxy, nil, nil, errOpenAICPSWSBorrowedTicketConflict
		}
	}
	cookie, borrowedProxy, release, err := pinner.CodexGatewayPinWSRequest(ctx, headers, proxy, account.ID, account.Concurrency)
	if err != nil {
		return proxy, nil, release, err
	}
	if cookie == "" {
		if AstraBorrowingRequiredFromContext(ctx) {
			return proxy, nil, release, ErrAstraProxyUnavailable
		}
		return proxy, nil, release, nil
	}
	anchor := &codexWSAnchorTurn{cookie: cookie, proxyURL: borrowedProxy}
	replaceCodexWSAnchorCookie(headers, cookie)
	return borrowedProxy, anchor, release, nil
}
