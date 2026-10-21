package service

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// 原版 Images adapter 只支持非流式 JSON；不转为 Responses 或上传协议。
func (s *OpenAIGatewayService) forwardOpenAICPSImages(ctx context.Context, c *gin.Context, a *Account, body []byte, p *OpenAIImagesRequest, mapped string) (*OpenAIForwardResult, error) {
	if err := ValidateOpenAICPSAccount(a); err != nil {
		return nil, err
	}
	if p.Stream || !strings.HasPrefix(strings.ToLower(p.ContentType), "application/json") || !gjson.ValidBytes(body) || !gjson.ParseBytes(body).IsObject() {
		return nil, rejectOpenAICPSPolicy(c, "CPS images support non-streaming JSON only; multipart and streaming are unsupported")
	}
	if mapped != "" && mapped != p.Model {
		return nil, rejectOpenAICPSPolicy(c, "CPS images require the requested model to match channel routing")
	}
	if !GroupAllowsImageGenerationLatest(ctx, apiKeyGroup(getAPIKeyFromContext(c))) {
		c.JSON(http.StatusForbidden, gin.H{"error": gin.H{"type": "permission_error", "message": ImageGenerationPermissionMessage()}})
		return nil, fmt.Errorf("image generation disabled for group")
	}
	if err := checkAccountRequestIntegrity(c, a, body, body); err != nil {
		return nil, err
	}
	start := time.Now()
	ctx, release := detachUpstreamContext(ctx)
	defer release()
	ctx = withOpenAIPluginBypass(withOpenAICPSBypass(ctx))
	if !a.IsOpenAICPSCodexTicketEnabled() {
		ctx = WithAstraTicketBorrowingDisabled(ctx)
	}
	ctx = WithHTTPUpstreamRedirectsDisabled(WithHTTPUpstreamProfile(ctx, HTTPUpstreamProfileOpenAI))
	token, _, err := s.GetAccessToken(ctx, a)
	if err != nil {
		return nil, err
	}
	endpoint := "https://chatgpt.com/backend-api/codex/images/generations"
	if p.Endpoint == openAIImagesEditsEndpoint {
		endpoint = "https://chatgpt.com/backend-api/codex/images/edits"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header, err = s.buildOpenAICPSImageHeaders(ctx, c, a, token)
	if err != nil {
		return nil, err
	}
	req.Host = "chatgpt.com"
	if a.IsOpenAICPSCodexTicketEnabled() {
		if err = s.applyOpenAICodexTicketRequest(a, p.Model, req); err != nil {
			return nil, err
		}
	}
	resp, err := s.sendOpenAICPS(req, a)
	if err != nil {
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
		}
		return nil, err
	}
	if resp == nil || resp.Body == nil {
		return nil, fmt.Errorf("CPS images upstream returned no body")
	}
	defer resp.Body.Close()
	SetOpsUpstreamModel(c, p.Model)
	SetActualOpenAIUpstreamEndpoint(c, p.Endpoint)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, s.handleOpenAICPSHTTPError(ctx, c, a, resp, body)
	}
	response, err := ReadUpstreamResponseBody(resp.Body, s.cfg, c, openAITooLargeError)
	if err != nil {
		return nil, err
	}
	if !gjson.ValidBytes(response) || !gjson.ParseBytes(response).IsObject() {
		return nil, fmt.Errorf("CPS images upstream returned invalid JSON")
	}
	usage, seen := extractOpenAICPSUsageFromJSONBytes(response)
	result := &OpenAIForwardResult{Model: p.Model, BillingModel: p.Model, UpstreamModel: p.Model, Usage: usage, UsageUnavailable: !seen,
		ImageCount: extractOpenAIImageCountFromJSONBytes(response), ImageSize: p.SizeTier, ImageInputSize: p.Size,
		ImageOutputSizes: collectOpenAIResponseImageOutputSizesFromJSONBytes(response), Duration: time.Since(start),
		UpstreamEndpoint: p.Endpoint, RequestID: resp.Header.Get("x-request-id"), UpstreamHeaders: resp.Header, ResponseHeaders: resp.Header.Clone()}
	writeOpenAIPassthroughResponseHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)
	MarkResponseCommitted(c)
	c.Data(resp.StatusCode, "application/json", response)
	if snapshot := ParseCodexRateLimitHeaders(resp.Header); snapshot != nil {
		s.updateCodexUsageSnapshot(ctx, a.ID, snapshot)
	}
	return result, nil
}
