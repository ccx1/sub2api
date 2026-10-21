package service

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/klauspost/compress/zstd"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

var cpsEncoder struct {
	sync.Once
	value *zstd.Encoder
	err   error
}

func compressOpenAICPSBody(body []byte) ([]byte, error) {
	cpsEncoder.Do(func() {
		cpsEncoder.value, cpsEncoder.err = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.EncoderLevelFromZstd(3)), zstd.WithEncoderConcurrency(1))
	})
	if cpsEncoder.err != nil {
		return nil, cpsEncoder.err
	}
	return cpsEncoder.value.EncodeAll(body, nil), nil
}

func (s *OpenAIGatewayService) buildOpenAICPSRequest(ctx context.Context, c *gin.Context, account *Account, body []byte, token string) (*http.Request, error) {
	suffix := openAICPSOriginalRequestPathSuffix(c)
	compact := suffix == "/compact" || strings.HasPrefix(suffix, "/compact/")
	var err error
	body, err = normalizeOpenAICPSBody(body)
	if err != nil {
		return nil, err
	}
	if !compact && gjson.GetBytes(body, "stream").Type != gjson.True {
		body, err = sjson.SetBytes(body, "stream", true)
		if err != nil {
			return nil, err
		}
	}
	compressed, err := compressOpenAICPSBody(body)
	if err != nil {
		return nil, err
	}
	ctx = withOpenAIPluginBypass(withOpenAICPSBypass(ctx))
	ctx = WithOpenAICPSCookieRepository(WithOpenAICPSCookieContext(ctx, account, false), s.accountRepo)
	if !account.IsOpenAICPSCodexTicketEnabled() {
		ctx = WithAstraTicketBorrowingDisabled(ctx)
	}
	ctx = WithHTTPUpstreamRedirectsDisabled(WithHTTPUpstreamProfile(ctx, HTTPUpstreamProfileOpenAI))
	target := appendOpenAIResponsesRequestPathSuffix(chatgptCodexURL, suffix)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(compressed))
	if err != nil {
		return nil, err
	}
	request.Header, err = s.buildOpenAICPSHeaders(ctx, c, account, token, body)
	if err != nil {
		return nil, err
	}
	request.Host = "chatgpt.com"
	request.Header.Set("Content-Encoding", "zstd")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "text/event-stream")
	if !compact && HasCompactionTriggerInInput(body) {
		ensureOpenAIRemoteCompactionV2BetaFeature(request.Header)
	}
	hint := "model=" + gjson.GetBytes(body, "model").String()
	if tier := gjson.GetBytes(body, "service_tier").String(); tier != "" {
		hint += ";tier=" + tier
	}
	request.Header.Set("X-Codex-Routing-Hint", hint)
	if compact {
		request.Header.Set("Accept", "application/json")
	}
	return request, nil
}

// 普通协议头保留多值，身份、逐跳、传输与下游环境头由本级重建。
func (s *OpenAIGatewayService) buildOpenAICPSHeaders(ctx context.Context, c *gin.Context, account *Account, token string, payload ...[]byte) (http.Header, error) {
	headers := make(http.Header)
	if c != nil && c.Request != nil {
		for key, values := range c.Request.Header {
			if openAICPSHeaderAllowed(strings.ToLower(key), c.Request.Header) {
				headers[key] = append([]string(nil), values...)
			}
		}
	}
	identityHeaders, err := s.buildOpenAICPSModelHeaders(ctx, account, token)
	if err != nil {
		return nil, err
	}
	for key, values := range identityHeaders {
		headers[key] = values
	}
	if c != nil && c.Request != nil && headers.Get("session-id") == "" {
		if alias := c.GetHeader("session_id"); validOpenAICPSProtocolHeader(alias) {
			headers.Set("session-id", alias)
		}
	}
	body := openAICPSRequestBody(c, nil)
	if len(payload) > 0 {
		body = payload[0]
	}
	accountBody := body
	if len(body) > 0 {
		body, err = s.scopeOpenAICPSBody(c, account, body)
		if err != nil {
			return nil, err
		}
		applyOpenAICPSContextHeaders(headers, extractOpenAICPSContext(headers, body))
	}
	s.guardOpenAICodexTurnStateEcho(c, account, headers)
	s.scopeOpenAICPSHeaders(c, account, headers, accountBody)
	return headers, nil
}

func openAICPSHeaderAllowed(name string, inbound http.Header) bool {
	for _, field := range strings.Split(inbound.Get("Connection"), ",") {
		if strings.EqualFold(strings.TrimSpace(field), name) {
			return false
		}
	}
	if strings.HasPrefix(name, "cf-") || strings.HasPrefix(name, "x-forwarded-") || strings.HasPrefix(name, "x-stainless-") || strings.HasPrefix(name, "sec-ch-ua") || strings.HasPrefix(name, "sec-fetch-") || strings.HasPrefix(name, "sec-websocket-") || strings.HasPrefix(name, "x-grok-") || strings.HasPrefix(name, "x-xai-") {
		return false
	}
	switch name {
	case "authorization", "x-api-key", "x-goog-api-key", "cookie", "cookie2", "chatgpt-account-id", "chatgpt-project-id", "openai-organization", "openai-project",
		"x-openai-actor-authorization", "x-openai-account-routing-override", "x-openai-fedramp", "x-openai-internal-codex-residency", "x-codex-installation-id", "x-oai-attestation", "x-oai-is", "x-oai-is-update",
		"user-agent", "originator", "version", "host", "content-length", "content-encoding", "content-type", "accept", "openai-beta", "accept-encoding", "x-request-id", "session_id", "x-codex-turn-id",
		"connection", "upgrade", "keep-alive", "transfer-encoding", "te", "trailer", "proxy-authorization", "proxy-authenticate", "proxy-connection",
		"forwarded", "via", "cdn-loop", "x-real-ip", "true-client-ip", "origin", "referer":
		return false
	default:
		return true
	}
}
