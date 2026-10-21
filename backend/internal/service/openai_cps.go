package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type openAICPSBypassKey struct{}

func withOpenAICPSBypass(ctx context.Context) context.Context {
	return context.WithValue(ctx, openAICPSBypassKey{}, true)
}

func openAICPSBypassed(ctx context.Context) bool {
	return ctx != nil && ctx.Value(openAICPSBypassKey{}) == true
}

const openAICPSBodyKey = "openai_cps_raw_body"

// 只保存协议正文；鉴权、分组权限与显式策略仍在入口校验。
func SetOpenAICPSRequestBody(c *gin.Context, body []byte) {
	c.Set(openAICPSBodyKey, append([]byte(nil), body...))
	if c.Request != nil {
		c.Request = c.Request.WithContext(WithOpenAICPSRequestScope(c.Request.Context(), body))
	}
	captureOpenAICPSRequestPath(c, body)
}

func openAICPSRequestBody(c *gin.Context, fallback []byte) []byte {
	if c == nil {
		return fallback
	}
	if value, ok := c.Get(openAICPSBodyKey); ok {
		if body, ok := value.([]byte); ok && len(body) > 0 {
			return body
		}
	}
	return fallback
}

// 仅吸收 CPS 原版合同，管理员显式策略在发送前验证。
func (s *OpenAIGatewayService) forwardOpenAICPS(ctx context.Context, c *gin.Context, account *Account, body []byte) (*OpenAIForwardResult, error) {
	defer restoreOpenAICPSRequestPath(c)()
	if err := ValidateOpenAICPSAccount(account); err != nil {
		return nil, err
	}
	start := time.Now()
	requestedModel := gjson.GetBytes(body, "model").String()
	if routing, ok := openAIForwardModelFromContext(ctx); ok && routing.model != "" && routing.model != requestedModel {
		return nil, rejectOpenAICPSPolicy(c, "CPS raw mode requires the requested model to match channel routing")
	}
	if c.GetBool("openai_cps_reasoning_policy_required") {
		return nil, rejectOpenAICPSPolicy(c, "CPS raw mode conflicts with the configured reasoning policy")
	}
	model := gjson.GetBytes(body, "model").String()
	policyBody, err := s.applyOpenAIFastPolicyToBody(ctx, account, model, body)
	if err != nil {
		var blocked *OpenAIFastBlockedError
		if errors.As(err, &blocked) {
			writeOpenAIFastPolicyBlockedResponse(c, blocked)
		}
		return nil, err
	}
	if !bytes.Equal(policyBody, body) {
		return nil, rejectOpenAICPSPolicy(c, "CPS raw mode conflicts with the configured service tier policy")
	}
	if err := s.checkOpenAICPSAdmission(ctx, c, account, body); err != nil {
		return nil, err
	}
	token, _, err := s.GetAccessToken(ctx, account)
	if err != nil {
		return nil, err
	}
	body, err = normalizeOpenAICPSBody(body)
	if err != nil {
		return nil, rejectOpenAICPSPolicy(c, err.Error())
	}
	ctx, err = s.freezeOpenAICPSProfile(ctx, account)
	if err != nil {
		return nil, err
	}
	binding, err := s.openAICPSContinuationFor(c, account, body)
	if err != nil {
		return nil, rejectOpenAICPSPolicy(c, err.Error())
	}
	body, err = s.scopeOpenAICPSBody(c, account, body)
	if err != nil {
		return nil, err
	}
	upstreamCtx, release := detachUpstreamContext(ctx)
	defer release()
	upstreamCtx = withOpenAIPluginBypass(withOpenAICPSBypass(upstreamCtx))
	if !account.IsOpenAICPSCodexTicketEnabled() {
		upstreamCtx = WithAstraTicketBorrowingDisabled(upstreamCtx)
	}
	var headerGuard *openAIFirstOutputHeaderGuard
	if timeout := s.openAICPSFirstOutputTimeout(c, body); timeout > 0 {
		upstreamCtx, headerGuard = newOpenAIFirstOutputHeaderGuard(upstreamCtx, func() {}, start.Add(timeout))
		defer headerGuard.close()
	}
	var response *http.Response
	var connection string
	response, connection, err = s.executeOpenAICPSWithPrecommit(upstreamCtx, openAICPSAttemptInput{c: c, account: account, body: body, token: token, binding: binding, start: start})
	if headerGuard != nil && headerGuard.stopHeaderWait() {
		if response != nil && response.Body != nil {
			response.Body.Close()
		}
		return nil, fmt.Errorf("CPS response headers: %w", errOpenAISSEFirstOutput)
	}
	if err != nil {
		if response != nil && response.Body != nil {
			response.Body.Close()
		}
		return nil, err
	}
	if response == nil || response.Body == nil {
		return nil, fmt.Errorf("CPS upstream returned no response body")
	}
	defer response.Body.Close()
	SetActualOpenAIUpstreamEndpoint(c, openAIResponsesUpstreamEndpoint)
	SetOpsUpstreamModel(c, model)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, s.handleOpenAICPSHTTPError(ctx, c, account, response, body)
	}
	result, err := s.deliverOpenAICPS(ctx, c, account, response, start, body)
	result.Model, result.UpstreamModel = requestedModel, model
	result.ServiceTier = extractOpenAIServiceTierFromBody(body)
	result.ReasoningEffort = CanonicalRequestedReasoningEffort(body, model)
	result.UpstreamEndpoint = openAIResponsesUpstreamEndpoint
	result.UpstreamHeaders, result.ResponseHeaders = response.Header, response.Header
	result.RequestID = response.Header.Get("x-request-id")
	result.UpstreamResponseModel = observedUpstreamResponseModel(c)
	result.UpstreamResponseModelConflict = observedUpstreamResponseModelConflict(c)
	result.UpstreamResponseServiceTier = observedUpstreamResponseServiceTier(c)
	if result.ImageCount > 0 {
		image, imageErr := resolveOpenAIResponsesImageBillingConfigDetailedFromBody(body, model)
		if imageErr == nil {
			result.BillingModel, result.ImageSize, result.ImageInputSize = image.Model, image.SizeTier, image.InputSize
		}
	}
	if result.ResponseID != "" {
		continuationBody := body
		if err != nil || result.UpstreamTerminalEvent != "response.completed" && result.UpstreamTerminalEvent != "response.done" {
			continuationBody, _ = sjson.SetBytes(body, "store", false)
			connection = ""
		}
		s.bindOpenAICPSContinuation(ctx, c, account, continuationBody, result.ResponseID, connection)
	}
	if snapshot := ParseCodexRateLimitHeaders(response.Header); snapshot != nil {
		s.updateCodexUsageSnapshot(ctx, account.ID, snapshot)
	}
	if err != nil {
		result.streamReadIncomplete = true
	}
	return result, err
}

func rejectOpenAICPSPolicy(c *gin.Context, message string) error {
	MarkOpsClientBusinessLimited(c, OpsClientBusinessLimitedReasonLocalPolicyDenied)
	c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"type": "invalid_request_error", "message": message}})
	return errors.New(message)
}

func (s *OpenAIGatewayService) checkOpenAICPSAdmission(ctx context.Context, c *gin.Context, account *Account, body []byte) error {
	restriction := s.detectCodexClientRestriction(c, account, body)
	if restriction.Enabled && !restriction.Matched {
		c.JSON(http.StatusForbidden, gin.H{"error": gin.H{"type": "permission_error", "message": CodexClientRestrictionMessage(restriction)}})
		return errors.New("CPS client restriction rejected request")
	}
	if IsExplicitImageGenerationIntent("/v1/responses", gjson.GetBytes(body, "model").String(), body) && !GroupAllowsImageGenerationLatest(ctx, apiKeyGroup(getAPIKeyFromContext(c))) {
		c.JSON(http.StatusForbidden, gin.H{"error": gin.H{"type": "permission_error", "message": ImageGenerationPermissionMessage()}})
		return errors.New("image generation disabled for group")
	}
	return checkAccountRequestIntegrity(c, account, body, body)
}

func (s *OpenAIGatewayService) sendOpenAICPS(request *http.Request, account *Account) (*http.Response, error) {
	borrowed := s.codexTicketRequestBound(request, account)
	request = request.WithContext(WithOpenAICPSCookieRepository(WithOpenAICPSCookieContext(request.Context(), account, borrowed), s.accountRepo))
	// 取得连接后失败可能已经执行，禁止换账号盲目重放。
	var connected atomic.Bool
	trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }}
	request = request.WithContext(httptrace.WithClientTrace(request.Context(), trace))
	response, err := s.doOpenAIUpstream(request, resolveAccountProxyURL(account), account)
	if err != nil && request.Context().Err() == nil {
		var reported *randomProxyReportedTransportError
		if classifyUpstreamTransportError(err).Persistent && !errors.As(err, &reported) && !ReportRandomProxyTransportFailure(request.Context(), account, s.accountRepo, err) {
			s.tempUnscheduleOpenAITransportError(request.Context(), account, sanitizeUpstreamErrorMessage(err.Error()))
		}
	}
	if err != nil && connected.Load() {
		return response, fmt.Errorf("CPS upstream execution result is uncertain; request was not replayed: %w", err)
	}
	return response, err
}

func (s *OpenAIGatewayService) handleOpenAICPSHTTPError(ctx context.Context, c *gin.Context, account *Account, resp *http.Response, body []byte) error {
	payload := s.readUpstreamErrorBody(resp)
	message := strings.TrimSpace(extractUpstreamErrorMessage(payload))
	if getAPIKeyFromContext(c) != nil && !openAICPSCreateDependsOnServerState(body) && openAICPSHTTPRejectionProof(resp.StatusCode, resp.Header, payload) != nil && s.shouldFailoverOpenAIUpstreamResponse(account, resp.StatusCode, message, payload) {
		return s.handleFailoverErrorResponsePassthrough(ctx, resp, c, account, body, payload)
	}
	setOpsUpstreamError(c, resp.StatusCode, sanitizeUpstreamErrorMessage(message), "")
	s.handleOpenAIAccountUpstreamError(ctx, account, resp.StatusCode, resp.Header, payload, gjson.GetBytes(body, "model").String())
	writeOpenAIPassthroughResponseHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)
	MarkResponseCommitted(c)
	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/json"
	}
	c.Data(resp.StatusCode, contentType, payload)
	return fmt.Errorf("CPS upstream rejected request: status=%d", resp.StatusCode)
}
