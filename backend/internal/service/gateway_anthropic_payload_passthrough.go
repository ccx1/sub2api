package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"io"
	"net/http"
	"strings"
	"time"
)

func (s *GatewayService) forwardAnthropicAPIKeyPassthroughWithInput(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	input anthropicPassthroughForwardInput,
) (*ForwardResult, error) {
	if c != nil && c.Writer.Written() {
		return nil, errors.New("cannot begin Anthropic payload passthrough after response commitment")
	}
	token, tokenType, err := s.GetAccessToken(ctx, account)
	if err != nil {
		return nil, err
	}
	if tokenType != "apikey" {
		return nil, fmt.Errorf("anthropic api key passthrough requires apikey token, got: %s", tokenType)
	}
	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}
	// Keep cancellation attached. No retry, redirect, tool recovery or detached drain.
	req, _, err := s.buildUpstreamRequestAnthropicAPIKeyPassthrough(WithHTTPUpstreamPayloadPreserved(WithHTTPUpstreamRedirectsDisabled(ctx)), c, account, input.Body, token)
	if err != nil {
		return nil, err
	}
	req.GetBody = nil // also disables transport-level replay of this POST
	if c != nil {
		c.Set("anthropic_passthrough", true)
		c.Set("anthropic_payload_passthrough", true)
	}
	resp, err := s.httpUpstream.DoWithTLS(withAccountRegionalEgress(req, account), proxyURL, account.ID, account.Concurrency, s.tlsFPProfileService.ResolveTLSProfile(account))
	if resp != nil {
		RecordRandomProxyUsage(ctx, account, s.accountRepo)
	} else if proxyURL != "" {
		ReportRandomProxyTransportFailure(ctx, account, s.accountRepo, err)
	}
	if err != nil {
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		// The handler must terminate without inventing a frame or replaying a POST.
		if c != nil && !c.Writer.Written() {
			c.Status(http.StatusBadGateway)
			c.Writer.WriteHeaderNow()
		}
		if !errors.Is(err, context.Canceled) {
			scheduleOllamaCloudUsageActivity(s.deferredService, account)
		}
		InflightReservationFromContext(ctx).RetainUntilExpiry()
		return nil, errors.New("anthropic passthrough transport failed")
	}
	if resp == nil || resp.Body == nil {
		if c != nil && !c.Writer.Written() {
			c.Status(http.StatusBadGateway)
			c.Writer.WriteHeaderNow()
		}
		InflightReservationFromContext(ctx).RetainUntilExpiry()
		return nil, errors.New("anthropic passthrough: empty response")
	}
	defer func() { _ = resp.Body.Close() }()
	if input.Parsed != nil && input.Parsed.OnUpstreamAccepted != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		input.Parsed.OnUpstreamAccepted()
	}
	observed, relayErr := s.relayAnthropicPayload(ctx, resp, c, account, input.RequestStream, input.StartTime)
	result := &ForwardResult{
		RequestID: resp.Header.Get("x-request-id"), UpstreamHeaders: resp.Header,
		Usage: *observed.usage, UsageUnavailable: observed.usageUnavailable,
		PassthroughUsage: observed.passthroughUsage,
		UsageIncomplete:  !observed.passthroughUsage.complete(), UpstreamHTTPStatus: resp.StatusCode,
		Model: input.OriginalModel, UpstreamModel: input.RequestModel,
		UpstreamResponseModel:         observedUpstreamResponseModel(c),
		UpstreamResponseModelConflict: observedUpstreamResponseModelConflict(c),
		UpstreamResponseServiceTier:   observedUpstreamResponseServiceTier(c),
		Stream:                        input.RequestStream, Duration: time.Since(input.StartTime),
		FirstTokenMs: observed.firstTokenMs, ClientDisconnect: observed.clientDisconnect,
	}
	if result.UsageUnavailable || result.UsageIncomplete || relayErr != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		InflightReservationFromContext(ctx).RetainUntilExpiry()
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Error responses are already delivered verbatim and cannot become success usage.
		scheduleOllamaCloudUsageActivity(s.deferredService, account)
		return result, fmt.Errorf("anthropic passthrough upstream status %d", resp.StatusCode)
	}
	return result, relayErr
}

func (s *GatewayService) buildUpstreamRequestAnthropicAPIKeyPassthrough(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
	token string,
) (*http.Request, []byte, error) {
	if !account.IsAnthropicPayloadPassthroughEnabled() {
		return s.buildUpstreamRequestAnthropicAPIKeyCompatibility(ctx, c, account, body, token)
	}
	targetURL := claudeAPIURL
	baseURL := getAnthropicGatewayBaseURL(account)
	protocolURL, err := s.anthropicUpstreamTargetURL(account, "/v1/messages")
	if err != nil {
		return nil, nil, err
	}
	if protocolURL != "" {
		targetURL = protocolURL
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}

	if c != nil && c.Request != nil {
		for key, values := range c.Request.Header {
			lowerKey := strings.ToLower(strings.TrimSpace(key))
			if !allowedHeaders[lowerKey] {
				continue
			}
			wireKey := resolveWireCasing(key)
			for _, v := range values {
				addHeaderRaw(req.Header, wireKey, v)
			}
		}
	}

	// 覆盖入站鉴权残留，并注入上游认证
	req.Header.Del("authorization")
	req.Header.Del("x-api-key")
	req.Header.Del("x-goog-api-key")
	req.Header.Del("cookie")
	// Ollama Cloud Anthropic 兼容端点按实际 base_url 强制 Bearer（同上方
	// targetURL 的 base 取值），其余保持 extra/default 行为。
	setAnthropicAPIKeyAuthHeader(req.Header, account, token, baseURL)

	if getHeaderRaw(req.Header, "content-type") == "" {
		setHeaderRaw(req.Header, "content-type", "application/json")
	}
	if getHeaderRaw(req.Header, "anthropic-version") == "" {
		setHeaderRaw(req.Header, "anthropic-version", "2023-06-01")
	}

	// Explicit account header policy remains effective; payload bytes never change.
	account.ApplyHeaderOverrides(req.Context(), req.Header)
	// Disable implicit transport decompression so the response entity is relayed
	// byte for byte, including when an upstream ignores the identity preference.
	req.Header.Set("Accept-Encoding", "identity")
	for _, value := range req.Header.Values("Connection") {
		for _, key := range strings.Split(value, ",") {
			req.Header.Del(strings.TrimSpace(key))
		}
	}
	for _, key := range []string{"Connection", "Proxy-Connection", "Keep-Alive", "Transfer-Encoding", "TE", "Trailer", "Upgrade", "Content-Length"} {
		req.Header.Del(key)
	}

	policyBody := bytes.TrimPrefix(body, []byte{0xef, 0xbb, 0xbf})
	if err := checkAPIKeyLongContextBeforeForward(ctx, c, s.billingService, policyBody, gjson.GetBytes(policyBody, "model").String()); err != nil {
		return nil, nil, err
	}
	if err := s.verifyAnthropicDeepseekFiles(ctx, c, account, req.URL, policyBody); err != nil {
		return nil, nil, err
	}
	if original, ok := pkghttputil.OriginalMessagesPayload(ctx); ok && original.Encoding != "" && original.Encoding != "identity" {
		// Policies above inspect decoded bytes; only the transport uses the
		// original compressed entity and its Content-Encoding.
		req.Body = io.NopCloser(bytes.NewReader(original.Wire))
		req.ContentLength = int64(len(original.Wire))
		req.Header.Set("Content-Encoding", original.Encoding)
		req.GetBody = nil
		body = original.Wire
	}
	return req, body, nil
}
