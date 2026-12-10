package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/service/basispoints"
	"github.com/Wei-Shaw/sub2api/internal/util/logredact"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

var excelBPSReplay basispoints.ReplayCache
var excelBPSCatalog basispoints.CatalogCache

// BPS uses the account's OAuth credentials, so authentication failures must
// update the same scheduling state as ordinary OpenAI requests. Keep arbitrary
// BPS error text (which may echo request data) out of persisted account reasons.
func (s *OpenAIGatewayService) handleExcelBPSUnauthorized(ctx context.Context, account *Account, status int, headers http.Header, raw []byte, token ...string) {
	if status == http.StatusUnauthorized && !isQualityObservation(ctx) && len(token) > 0 && s.excelGrant != nil {
		if err := s.excelGrant.RejectAccessToken(ctx, account.ID, token[0]); err != nil {
			logger.LegacyPrintf("service.openai_excel_bps", "Excel grant rejection update failed: account_id=%d", account.ID)
		}
		return
	}
	if status != http.StatusUnauthorized || s.rateLimitService == nil || isQualityObservation(ctx) {
		return
	}
	fields := map[string]string{"message": "Excel BPS authentication failed"}
	code := extractUpstreamErrorCode(raw)
	if code == "token_invalidated" || code == "token_revoked" {
		fields["code"] = code
	}
	authError := map[string]any{"error": fields}
	if gjson.GetBytes(raw, "detail").String() == "Unauthorized" {
		authError["detail"] = "Unauthorized"
	}
	body, _ := json.Marshal(authError)
	stateCtx, cancel := openAIAccountStateContext(ctx)
	defer cancel()
	s.rateLimitService.HandleUpstreamError(stateCtx, account, status, headers, body)
}

func (s *OpenAIGatewayService) moveExcelBPSOn403(ctx context.Context, account *Account) bool {
	target, enabled := account.ExcelBPS403GroupTarget()
	if !enabled || isQualityObservation(ctx) {
		return false
	}
	repo, ok := s.accountRepo.(AccountExcelBPSGroupRepository)
	if !ok {
		return false
	}
	stateCtx, cancel := openAIAccountStateContext(ctx)
	defer cancel()
	changed, err := repo.MoveExcelBPSOn403(stateCtx, account)
	if err != nil {
		logger.LegacyPrintf("service.openai_excel_bps", "automatic group action failed: account_id=%d error_type=%T", account.ID, err)
		return false
	}
	if changed {
		logger.LegacyPrintf("service.openai_excel_bps", "automatically updated groups after upstream HTTP 403: account_id=%d target_group_id=%d", account.ID, target)
	}
	return changed
}

func (s *OpenAIGatewayService) disableExcelBPSOn403(ctx context.Context, account *Account) bool {
	if !account.IsExcelBPSAutoDisableOn403Enabled() || isQualityObservation(ctx) {
		return false
	}
	repo, ok := s.accountRepo.(AccountExcelBPSRepository)
	if !ok {
		return false
	}
	stateCtx, cancel := openAIAccountStateContext(ctx)
	defer cancel()
	changed, err := repo.DisableExcelBPSOn403(stateCtx, account)
	if err != nil {
		// Do not log upstream bodies, credentials or database query arguments.
		logger.LegacyPrintf("service.openai_excel_bps", "auto-disable failed: account_id=%d error_type=%T", account.ID, err)
		return false
	}
	if changed {
		logger.LegacyPrintf("service.openai_excel_bps", "automatically disabled Excel BPS after upstream HTTP 403: account_id=%d", account.ID)
	}
	return changed
}

func (s *OpenAIGatewayService) excelBPSImageRelay(ctx context.Context) (*basispoints.ImageRelay, error) {
	settings, err := s.settingService.GetExcelBPSImageRelaySettings(ctx)
	if err != nil {
		return nil, err
	}
	return s.excelBPSImageRelayForSettings(settings)
}

func (s *OpenAIGatewayService) excelBPSImageRelayForSettings(settings ExcelBPSImageRelaySettings) (*basispoints.ImageRelay, error) {
	if !settings.Enabled || settings.Mode == ExcelBPSImageModeNative {
		return nil, nil
	}
	var err error
	s.excelBPSImagesMu.Lock()
	defer s.excelBPSImagesMu.Unlock()
	if s.excelBPSImages == nil {
		dataDir := strings.TrimSpace(os.Getenv("DATA_DIR"))
		if dataDir == "" {
			dataDir = "./data"
		}
		s.excelBPSImages, err = basispoints.NewImageRelay(settings.BaseURL, filepath.Join(dataDir, "bps-images"))
	}
	if err == nil {
		err = s.excelBPSImages.Configure(settings.BaseURL, settings.Limits)
	}
	return s.excelBPSImages, err
}

func (s *OpenAIGatewayService) CloseExcelBPSImages() error {
	if s == nil {
		return nil
	}
	s.excelBPSImagesMu.Lock()
	defer s.excelBPSImagesMu.Unlock()
	return s.excelBPSImages.Close()
}

// ServeExcelBPSImage allows the upstream to retrieve an unguessable temporary URL.
func (s *OpenAIGatewayService) ServeExcelBPSImage(c *gin.Context) {
	relay, _ := s.excelBPSImageRelay(c.Request.Context())
	relay.ServeHTTP(c.Writer, c.Request)
}

func excelBPSAccountID(account *Account, accessToken string) string {
	if accountID := strings.TrimSpace(account.GetChatGPTAccountID()); accountID != "" {
		return accountID
	}
	claims, err := openai.DecodeIDToken(accessToken)
	if err != nil || claims.OpenAIAuth == nil {
		return ""
	}
	return strings.TrimSpace(claims.OpenAIAuth.ChatGPTAccountID)
}

func newExcelBPSRequest(ctx context.Context, body []byte, token, accountID string) (*http.Request, error) {
	return newExcelBPSRequestTo(ctx, basispoints.ResponsesURL, "text/event-stream", body, token, accountID)
}

func newExcelBPSRequestTo(ctx context.Context, targetURL, accept string, body []byte, token, accountID string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header = http.Header{
		"Authorization": {"Bearer " + token}, "Chatgpt-Account-Id": {accountID}, "X-Openai-Account-Id": {accountID},
		"X-Basispoints-Auth-Mode": {"chatgpt"}, "Content-Type": {"application/json"}, "Accept": {accept},
		"Origin": {"https://bps.openai.com"}, "User-Agent": {"Mozilla/5.0"},
		"X-Openai-Internal-Basispoints-Client-Product":       {"basispoints-excel-plugin"},
		"X-Openai-Internal-Basispoints-Client-Agent-Profile": {"excel"},
	}
	return req, nil
}

// doExcelBPSUpstream sends through the account's native egress chain (random
// proxy observation, bounded fixed-proxy fallback, TLS profile, request timing)
// without Codex ticket/header policies or OAuth plugins.
func (s *OpenAIGatewayService) doExcelBPSUpstream(req *http.Request, proxyURL string, account *Account) (resp *http.Response, err error) {
	defer func() {
		if err == nil {
			s.guardExcelBPSProgress(req.Context(), resp)
		}
	}()
	if _, err = resolveMode1TLSProfile(account); err != nil {
		return nil, err
	}
	req = req.WithContext(WithRegionalEgressBypass(withOpenAIPluginBypass(req.Context())))
	defer func() {
		if observeRandomProxyHTTPResult(req, account, s.accountRepo, resp, err) {
			err = &randomProxyReportedTransportError{err}
		}
	}()
	evidence := &excelBPSWriteEvidence{}
	req = evidence.request(req)
	defer func() { resp, err = evidence.observeResult(req, resp, err) }()
	if target, pinned := req.Context().Value(excelBPSPinnedEgressKey{}).(runtimeProxyEgress); pinned {
		return s.doOpenAIProxyAttempt(req, account, target)
	}
	if pinned, _ := req.Context().Value(excelBPSPinnedEgressKey{}).(bool); pinned {
		target := runtimeProxyEgress{url: proxyURL, proxyID: -1}
		if proxyURL == "" {
			target.proxyID = 0
		} else if account.Proxy != nil && account.Proxy.URL() == proxyURL {
			target.proxyID, target.proxyName = account.Proxy.ID, account.Proxy.Name
		}
		return s.doOpenAIProxyAttempt(req, account, target)
	}
	return s.doUpstreamWithProxyFallback(req.Context(), req, account, proxyURL)
}

// BPS deliberately bypasses Codex ticket/cookie injection and OAuth plugins:
// only the selected account's bearer and ChatGPT account ID belong on this host.
func (s *OpenAIGatewayService) forwardExcelBPS(ctx context.Context, c *gin.Context, account *Account, body []byte, start time.Time) (*OpenAIForwardResult, error) {
	fail := func(status int, code, message string, params ...string) (*OpenAIForwardResult, error) {
		// A compact keepalive may already have committed SSE headers. Otherwise
		// finish a single JSON response so the handler cannot append another error.
		committed := StopOpenAICompactSSEKeepaliveCommitted(c)
		MarkResponseCommitted(c)
		param := ""
		if len(params) > 0 {
			param = params[0]
		}
		if committed {
			writeOpenAICompactSSEFailureMessageParam(c, status, code, message, param)
		} else {
			errorType := "invalid_request_error"
			if status >= 500 {
				errorType = "server_error"
			}
			errorBody := gin.H{"type": errorType, "code": code, "message": message}
			if param != "" {
				errorBody["param"] = param
			}
			c.JSON(status, gin.H{"error": errorBody})
		}
		return nil, &excelBPSForwardError{code: code}
	}
	failLocalEgress := func(code, message string, cause error) (*OpenAIForwardResult, error) {
		result, _ := fail(http.StatusBadGateway, code, message)
		var sentinel error
		switch {
		case errors.Is(cause, ErrRandomProxyUnavailable):
			sentinel = ErrRandomProxyUnavailable
		case errors.Is(cause, ErrRandomProxyChanged):
			sentinel = ErrRandomProxyChanged
		}
		return result, &excelBPSForwardError{code: code, cause: sentinel}
	}
	originalModel := gjson.GetBytes(body, "model").String()
	model := account.GetMappedModel(originalModel)
	stream := gjson.GetBytes(body, "stream").Bool()
	clientCanceled := func() (*OpenAIForwardResult, error) {
		StopOpenAICompactSSEKeepaliveCommitted(c)
		MarkResponseCommitted(c)
		MarkOpsClientCancellation(c, stream)
		// No response or metered usage exists before headers; do not create a usage row.
		return nil, context.Canceled
	}
	// No output exists yet, so the handler may replay the request on another
	// account within its switch budget unless the client is already gone.
	failoverRateLimited := func(retryAfter string) (*OpenAIForwardResult, error) {
		if !isQualityObservation(ctx) {
			s.coolDownExcelBPS(ctx, account, retryAfter)
		}
		if isExcelBPSClientCancellation(c, ctx.Err()) {
			return clientCanceled()
		}
		return nil, newExcelBPSRateLimitedFailoverError(retryAfter)
	}
	var imageSettings ExcelBPSImageRelaySettings
	imageSettingsLoaded := false
	if IsExcelBPSImageAdmissionMarked(c) && !isQualityObservation(ctx) {
		var settingsErr error
		imageSettings, settingsErr = s.settingService.GetExcelBPSImageRelaySettings(ctx)
		if settingsErr != nil {
			if isExcelBPSClientCancellation(c, settingsErr) {
				return clientCanceled()
			}
			return fail(503, "basispoints_image_settings_unavailable", "Excel BPS image settings are unavailable")
		}
		imageSettingsLoaded = true
		// 准入发生在转换、摘要和上传之前；拒绝后仍可安全换号。
		release, admissionErr := s.admitExcelBPSImageRequest(c, imageSettings, len(body))
		if admissionErr != nil {
			return nil, admissionErr
		}
		defer release()
	}
	var err error
	body, _ = apicompat.ApplyCodexLegacyContext(ctx, body)
	body, err = sjson.SetBytes(body, "model", model)
	if err != nil {
		return fail(400, "basispoints_request_invalid", "Invalid model request")
	}
	identity, transient := resolveExcelBPSIdentity(c, body, getAPIKeyIDFromContext(c), account.IsRandomProxy())
	if identity != "" {
		body, err = sjson.SetBytes(body, "prompt_cache_key", identity)
		if err != nil {
			return nil, err
		}
	}
	if isOpenAIResponsesCompactPath(c) {
		var request map[string]any
		if err = json.Unmarshal(body, &request); err != nil {
			return fail(400, "basispoints_request_invalid", "Invalid compact request")
		}
		var input []any
		switch v := request["input"].(type) {
		case []any:
			input = v
		case string:
			input = []any{map[string]any{"role": "user", "content": v}}
		default:
			return fail(400, "basispoints_request_invalid", "Compact requires input")
		}
		request["input"] = append(input, map[string]any{"type": "compaction_trigger"})
		request["tool_choice"] = "none"
		body, err = json.Marshal(request)
		if err != nil {
			return nil, err
		}
	}
	scope := fmt.Sprintf("account:%d/key:%d/thread:%s", account.ID, getAPIKeyIDFromContext(c), identity)
	if transient {
		scope = "transient:" + scope
	}
	var replay *basispoints.ReplayCache
	var catalog *basispoints.CatalogCache
	if identity != "" {
		replay, catalog = &excelBPSReplay, &excelBPSCatalog
		if s.cfg != nil && s.cfg.Gateway.ExcelBPSStateRedisEnabled && !transient {
			store, ok := s.cache.(basispoints.StateStore)
			if !ok {
				return fail(503, "basispoints_state_unavailable", basispoints.ErrStateUnavailable.Error())
			}
			replay, catalog = basispoints.NewPersistentCaches(ctx, store)
		}
	}
	if err := basispoints.ValidateNewAgentMessage(body); err != nil {
		return fail(400, "basispoints_request_invalid", err.Error())
	}
	if account.IsExcelBPSIgnoreEncryptedContentEnabled() {
		stripped, stripErr := basispoints.StripEncryptedContent(body)
		if stripErr != nil {
			return fail(400, "basispoints_request_invalid", stripErr.Error())
		}
		body = stripped
	}
	if account.IsExcelBPSIgnoreImagesEnabled() {
		stripped, stripErr := basispoints.StripInputImages(body)
		if stripErr != nil {
			return fail(400, "basispoints_request_invalid", stripErr.Error())
		}
		// 内部调用只在真实图片出现时读取配置；网关调用复用准入快照。
		if !bytes.Equal(stripped, body) && !imageSettingsLoaded {
			var settingsErr error
			imageSettings, settingsErr = s.settingService.GetExcelBPSImageRelaySettings(ctx)
			if settingsErr != nil {
				return fail(503, "basispoints_image_settings_unavailable", "Excel BPS image settings are unavailable")
			}
			imageSettingsLoaded = true
		}
		if !imageSettings.Enabled {
			body = stripped
		}
	}
	upstreamBody, bridge, err := basispoints.PrepareWithCatalog(body, scope, replay, catalog)
	var images *basispoints.NativeImages
	var digestUsage OpenAIUsage
	// 仅内联图片需要读取图片配置；纯文本和现成 HTTPS/file_id 不触碰图片存储。
	if errors.Is(err, basispoints.ErrInlineImage) {
		if !imageSettingsLoaded {
			var settingsErr error
			imageSettings, settingsErr = s.settingService.GetExcelBPSImageRelaySettings(ctx)
			if settingsErr != nil {
				return fail(503, "basispoints_image_settings_unavailable", "Excel BPS image settings are unavailable")
			}
		}
		if imageSettings.Enabled {
			// 图片超过窗口时，先把最早的图片理解为文字描述，只保留最近的图片。
			if body, err = s.rollExcelBPSImages(ctx, c, account, body, scope, imageSettings, &digestUsage); err != nil {
				status, code, message := excelBPSImageDigestFailure(err)
				setOpsUpstreamError(c, status, "Excel BPS image description failed", "")
				return fail(status, code, message)
			}
		}
		if imageSettings.Enabled && imageSettings.Mode == ExcelBPSImageModeNative {
			images, err = basispoints.PrepareNativeImagesWithLimit(body, imageSettings.Limits.MaxImages)
			if err == nil {
				body, err = images.Body()
			}
		} else {
			relay, relayErr := s.excelBPSImageRelayForSettings(imageSettings)
			if relayErr != nil {
				return fail(503, "basispoints_image_relay_unavailable", "Excel BPS image relay is unavailable")
			}
			if relay == nil {
				return fail(400, "basispoints_request_invalid", err.Error())
			}
			body, err = relay.Rewrite(body, scope)
		}
		if err != nil {
			if errors.Is(err, basispoints.ErrImageRelayFull) {
				return fail(503, "basispoints_image_relay_full", err.Error())
			}
			if errors.Is(err, basispoints.ErrImageRelayStorage) {
				return fail(503, "basispoints_image_relay_unavailable", err.Error())
			}
			return fail(400, "basispoints_request_invalid", err.Error())
		}
		// 原生附件暂用有效占位 ID，完整协议校验通过后才允许上传。
		if images != nil {
			upstreamBody, bridge, err = images.PrepareWithCatalog(scope, replay, catalog)
		} else {
			upstreamBody, bridge, err = basispoints.PrepareWithCatalog(body, scope, replay, catalog)
		}
	}
	if err != nil {
		if errors.Is(err, basispoints.ErrStateUnavailable) || errors.Is(err, basispoints.ErrStateCapacity) {
			return fail(503, "basispoints_state_unavailable", err.Error())
		}
		var schemaErr *basispoints.ToolSchemaValidationError
		if errors.As(err, &schemaErr) {
			return fail(400, "basispoints_request_invalid", schemaErr.Error(), schemaErr.Path)
		}
		var contentErr *basispoints.ContentValidationError
		if errors.As(err, &contentErr) {
			return fail(400, "basispoints_request_invalid", err.Error(), contentErr.Path)
		}
		return fail(400, "basispoints_request_invalid", err.Error())
	}
	token, err := s.getExcelBPSAccessToken(ctx, account)
	if err != nil {
		if isExcelBPSClientCancellation(c, err) {
			return clientCanceled()
		}
		return fail(502, "basispoints_auth_unavailable", "Account OAuth credential is unavailable")
	}
	ctx = withOpenAICredentialTokenSnapshot(ctx, c, account, token)
	accountID := excelBPSAccountID(account, token)
	if accountID == "" {
		return fail(400, "basispoints_account_id_missing", "Excel BPS requires chatgpt_account_id")
	}
	attachmentProxy := ""
	if account.Proxy != nil {
		attachmentProxy = account.Proxy.URL()
	}
	if images != nil && images.HasImages() {
		// 上传与后续生成、修复沿用同一出口，不能在已上传后切换代理。
		ctx = context.WithValue(ctx, excelBPSPinnedEgressKey{}, true)
	}
	if images != nil && images.HasImages() {
		attachmentScope := ""
		if identity != "" {
			attachmentScope = scope + "\x00" + accountID + "\x00" + token
		}
		body, err = images.Upload(ctx, &s.excelBPSAttachments, attachmentScope, func(uploadCtx context.Context, img basispoints.InlineAttachment) (string, error) {
			SetActualOpenAIUpstreamEndpoint(c, "/basispoints/api/attachments")
			return s.uploadExcelBPSAttachment(uploadCtx, account, token, accountID, attachmentProxy, img)
		})
		if err != nil {
			if isExcelBPSClientCancellation(c, err) {
				return clientCanceled()
			}
			if errors.Is(err, ErrRandomProxyUnavailable) || errors.Is(err, ErrRandomProxyChanged) {
				recordExcelBPSAttachmentFailure(ctx, c, account, err, false)
				return failLocalEgress("basispoints_attachment_error", "Excel BPS attachment egress is unavailable", err)
			}
			status, code := http.StatusBadGateway, "basispoints_attachment_error"
			var uploadError *excelBPSAttachmentError
			if errors.As(err, &uploadError) {
				status = uploadError.status
			}
			if errors.Is(err, basispoints.ErrAttachmentBusy) {
				status = http.StatusServiceUnavailable
			}
			if status == http.StatusTooManyRequests && uploadError != nil {
				recordExcelBPSAttachmentFailure(ctx, c, account, err, true)
				return failoverRateLimited(uploadError.retryAfter)
			}
			recordExcelBPSAttachmentFailure(ctx, c, account, err, false)
			if status == http.StatusUnauthorized {
				return fail(status, code, "Excel BPS attachment authentication failed; request was not replayed")
			}
			return fail(status, code, "Excel BPS attachment upload failed; request was not replayed and account scheduling was not changed")
		}
		upstreamBody, bridge, err = bridge.Reprepare(body)
		if err != nil {
			return fail(400, "basispoints_request_invalid", err.Error())
		}
	}
	requestCtx := WithHTTPUpstreamRedirectsDisabled(WithHTTPUpstreamProfile(ctx, HTTPUpstreamProfileLongStream))

	SetActualOpenAIUpstreamEndpoint(c, "/basispoints/api/responses")
	SetOpsUpstreamModel(c, model)
	sent := time.Now()
	resp, proxyURL, err := s.doExcelBPSRequest(requestCtx, c, account, scope, upstreamBody, token, accountID)
	SetOpsLatencyMs(c, OpsUpstreamLatencyMsKey, time.Since(sent).Milliseconds())
	if err != nil {
		if isExcelBPSClientCancellation(c, err) {
			return clientCanceled()
		}
		return failLocalEgress("basispoints_transport_error", "Excel BPS connection failed; request was not replayed after sending", err)
	}
	replayTarget, replayRouteKnown := openAIResponseEgressTarget(resp)
	defer func() {
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
	}()
	if resp.StatusCode == http.StatusBadRequest {
		// 先释放响应持有的并发槽，再通过原出站封装固定实际出口重试。
		const maxRejectionBytes = 512 << 10
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxRejectionBytes+1))
		_ = resp.Body.Close()
		resp.Body = io.NopCloser(bytes.NewReader(raw))
		if failure := s.encryptedFunctionOutputFailover(ctx, account, resp.Header, raw); failure != nil {
			return nil, failure
		}
		if retryBody, retry := prepareExcelBPSInvalidEncryptedRetry(upstreamBody, raw); retry && replayRouteKnown && readErr == nil && len(raw) <= maxRejectionBytes && ctx.Err() == nil {
			// 仅加密恢复固定首次响应的实际出口，普通工具纠错保留原降级策略。
			retryCtx := context.WithValue(requestCtx, excelBPSPinnedEgressKey{}, replayTarget)
			retryReq, retryErr := newExcelBPSRequest(retryCtx, retryBody, token, accountID)
			if retryErr != nil {
				return fail(502, "basispoints_transport_error", "Excel BPS recovery request could not be prepared")
			}
			retryProxyID, retryProxyName := opsUpstreamProxyAttribution(account)
			if replayTarget.proxyID == 0 {
				retryProxyID, retryProxyName = nil, opsProxyNameDirect
			} else if replayTarget.proxyID > 0 {
				retryProxyID = &replayTarget.proxyID
				retryProxyName = strings.TrimSpace(replayTarget.proxyName)
				if retryProxyName == "" {
					retryProxyName = opsProxyNameUnnamed
				}
			}
			appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
				Platform: account.Platform, AccountID: account.ID, AccountName: account.Name,
				ProxyID: retryProxyID, ProxyName: retryProxyName,
				UpstreamStatusCode: resp.StatusCode, UpstreamRequestID: resp.Header.Get("x-request-id"),
				UpstreamURL: basispoints.ResponsesURL, Kind: "invalid_encrypted_content_retry",
				Message: "Excel BPS rejected encrypted reasoning; retrying once without opaque reasoning on the same route",
			})
			logger.LegacyPrintf("service.openai_excel_bps", "retrying invalid encrypted reasoning once: account_id=%d", account.ID)
			c.Set("excel_bps_upstream_attempt", c.GetInt("excel_bps_upstream_attempt")+1)
			// Do not re-enter proxy acquisition or transport retries after sending.
			resp, err = s.doExcelBPSUpstream(retryReq, proxyURL, account)
			SetOpsLatencyMs(c, OpsUpstreamLatencyMsKey, time.Since(sent).Milliseconds())
			if err != nil {
				if isExcelBPSClientCancellation(c, err) {
					return clientCanceled()
				}
				recordExcelBPSTransportFailure(ctx, c, account, scope, proxyURL, err, "encrypted_recovery", c.GetInt("excel_bps_upstream_attempt"), false)
				return fail(502, "basispoints_transport_error", "Excel BPS recovery connection failed; request was not replayed again")
			}
			upstreamBody = retryBody
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		observeBPSTestResponse(ctx, resp, model, token, gjson.GetBytes(raw, "error.code").String())
		// BPS throttles its own endpoint. A BPS 429 must not write Codex
		// quota/cooldown state; it cools only the BPS route and fails over.
		// Preserve the original rejection for Ops without exposing it to clients.
		// BPS errors can echo request fields, so redact before storing diagnostics.
		upstreamMessage := fmt.Sprintf("Excel BPS returned HTTP %d", resp.StatusCode)
		upstreamDetail := ""
		if s.cfg != nil && s.cfg.Gateway.LogUpstreamErrorBody {
			safeBody := excelBPSSanitizeErrorBody(string(raw), token, account)
			maxBytes := s.cfg.Gateway.LogUpstreamErrorBodyMaxBytes
			if maxBytes <= 0 {
				maxBytes = 2048
			}
			upstreamDetail, _ = sanitizeErrorBodyForStorage(safeBody, maxBytes)
			if message := strings.TrimSpace(extractUpstreamErrorMessage([]byte(safeBody))); message != "" {
				upstreamMessage = truncateString(message, 2048)
			}
		}
		// A failover attempt is only an event; the handler records the final state.
		kind := "failover"
		if resp.StatusCode != http.StatusTooManyRequests {
			kind = "http_error"
			setOpsUpstreamError(c, resp.StatusCode, upstreamMessage, upstreamDetail)
		}
		appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
			Platform: account.Platform, AccountID: account.ID, AccountName: account.Name,
			ProxyID: opsUpstreamProxyID(account), ProxyName: opsUpstreamProxyName(account),
			UpstreamStatusCode: resp.StatusCode, UpstreamRequestID: resp.Header.Get("x-request-id"),
			UpstreamURL: basispoints.ResponsesURL, Kind: kind,
			Message: upstreamMessage, Detail: upstreamDetail, UpstreamResponseBody: upstreamDetail,
		})
		if resp.StatusCode == http.StatusTooManyRequests {
			return failoverRateLimited(resp.Header.Get("Retry-After"))
		}
		if resp.StatusCode == http.StatusUnauthorized {
			s.handleExcelBPSUnauthorized(ctx, account, resp.StatusCode, resp.Header, raw, token)
			return fail(resp.StatusCode, "basispoints_upstream_error", "Excel BPS authentication failed; request was not replayed")
		}
		code := gjson.GetBytes(raw, "error.code").String()
		if isExcelBPSModelPermissionError(resp.StatusCode, code) {
			if !isQualityObservation(ctx) {
				s.coolDownExcelBPSModel(account, model)
			}
			return fail(resp.StatusCode, code, "This model is not available on the account's Excel BPS endpoint")
		}
		message := "Excel BPS rejected this request; account scheduling was not changed"
		errorCode := "basispoints_upstream_error"
		if resp.StatusCode == http.StatusBadRequest && isExcelBPSInvalidEncryptedContent(raw) {
			errorCode = "invalid_encrypted_content"
			message = "Excel BPS could not verify encrypted conversation state; resend the original plaintext history or start a new conversation"
		}
		if resp.StatusCode == http.StatusForbidden {
			// Apply group routing before the independent protocol switch is disabled.
			moved := s.moveExcelBPSOn403(ctx, account)
			disabled := s.disableExcelBPSOn403(ctx, account)
			switch {
			case moved && disabled:
				message = "Excel BPS rejected this request; Excel BPS was automatically disabled and account groups were updated; request was not replayed"
			case disabled:
				message = "Excel BPS rejected this request; Excel BPS was automatically disabled for this account; request was not replayed"
			case moved:
				message = "Excel BPS rejected this request; account groups were automatically updated; request was not replayed"
			}
		}
		return fail(resp.StatusCode, errorCode, message)
	}
	observeBPSTestResponse(ctx, resp, model, token, "")
	// BPS and Codex share quota. Refresh at the HTTP boundary even if the client
	// disconnects or a later stream/protocol error prevents normal completion.
	s.UpdateCodexUsageSnapshotFromHeaders(ctx, account.ID, resp.Header)
	var rateLimitedAfterOutput atomic.Bool
	converted := bridge.StreamWithRepairs(requestCtx, resp.Body, func(repairCtx context.Context, failed map[string]any, validation error) (map[string]any, error) {
		correctedBody, err := basispoints.BuildToolRepairRequest(upstreamBody, failed, validation)
		if err != nil {
			return nil, err
		}
		repairReq, err := newExcelBPSRequest(repairCtx, correctedBody, token, accountID)
		if err != nil {
			return nil, err
		}
		repairResp, err := s.doExcelBPSUpstream(repairReq, proxyURL, account)
		if err != nil {
			if repairCtx.Err() != nil {
				return nil, repairCtx.Err()
			}
			return nil, fmt.Errorf("excel BPS correction connection failed")
		}
		defer func() { _ = repairResp.Body.Close() }()
		stop := context.AfterFunc(repairCtx, func() { _ = repairResp.Body.Close() })
		defer stop()
		if repairResp.StatusCode < 200 || repairResp.StatusCode >= 300 {
			raw, _ := io.ReadAll(io.LimitReader(repairResp.Body, 512<<10))
			if repairResp.StatusCode == http.StatusTooManyRequests {
				// Output was already accepted: cool the route, never replay the request.
				s.coolDownExcelBPS(repairCtx, account, repairResp.Header.Get("Retry-After"))
				rateLimitedAfterOutput.Store(true)
				return nil, errExcelBPSRateLimitedAfterOutput
			}
			s.handleExcelBPSUnauthorized(repairCtx, account, repairResp.StatusCode, repairResp.Header, raw, token)
			if isExcelBPSModelPermissionError(repairResp.StatusCode, gjson.GetBytes(raw, "error.code").String()) && !isQualityObservation(repairCtx) {
				s.coolDownExcelBPSModel(account, model)
			}
			if repairResp.StatusCode == http.StatusForbidden && !isExcelBPSModelPermissionError(repairResp.StatusCode, gjson.GetBytes(raw, "error.code").String()) {
				s.moveExcelBPSOn403(repairCtx, account)
				s.disableExcelBPSOn403(repairCtx, account)
			}
			return nil, fmt.Errorf("excel BPS correction returned HTTP %d", repairResp.StatusCode)
		}
		s.UpdateCodexUsageSnapshotFromHeaders(repairCtx, account.ID, repairResp.Header)
		upstreamBody = correctedBody
		return basispoints.ReadToolRepairResponse(repairResp.Body)
	}, func(repairCtx context.Context) (io.ReadCloser, error) {
		repairBody, err := basispoints.RepairRequest(upstreamBody)
		if err != nil {
			return nil, err
		}
		retry, err := newExcelBPSRequest(repairCtx, repairBody, token, accountID)
		if err != nil {
			return nil, err
		}
		repaired, err := s.doExcelBPSUpstream(retry, proxyURL, account)
		if err != nil {
			return nil, fmt.Errorf("excel BPS tool correction transport failed")
		}
		if repaired.StatusCode < 200 || repaired.StatusCode >= 300 {
			raw, _ := io.ReadAll(io.LimitReader(repaired.Body, 512<<10))
			_ = repaired.Body.Close()
			if repaired.StatusCode == http.StatusTooManyRequests {
				s.coolDownExcelBPS(repairCtx, account, repaired.Header.Get("Retry-After"))
				rateLimitedAfterOutput.Store(true)
				return nil, errExcelBPSRateLimitedAfterOutput
			}
			s.handleExcelBPSUnauthorized(repairCtx, account, repaired.StatusCode, repaired.Header, raw, token)
			if isExcelBPSModelPermissionError(repaired.StatusCode, gjson.GetBytes(raw, "error.code").String()) && !isQualityObservation(repairCtx) {
				s.coolDownExcelBPSModel(account, model)
			}
			if repaired.StatusCode == http.StatusForbidden && !isExcelBPSModelPermissionError(repaired.StatusCode, gjson.GetBytes(raw, "error.code").String()) {
				s.moveExcelBPSOn403(repairCtx, account)
				s.disableExcelBPSOn403(repairCtx, account)
			}
			return nil, fmt.Errorf("excel BPS tool correction returned HTTP %d", repaired.StatusCode)
		}
		s.UpdateCodexUsageSnapshotFromHeaders(repairCtx, account.ID, repaired.Header)
		return repaired.Body, nil
	})
	defer func() { _ = converted.Close() }()
	// The bridge sees the body after group policy mapping. Keep the original
	// client effort for usage display, and the BPS-normalized effort for billing.
	requestedEffort := coalesceRequestedReasoningEffort(RequestedReasoningEffortFromContext(ctx), &bridge.RequestedEffort)
	result := &OpenAIForwardResult{Model: originalModel, UpstreamModel: model, UpstreamEndpoint: "/basispoints/api/responses", Stream: stream, ReasoningEffort: &bridge.Effort, RequestedReasoningEffort: requestedEffort, RequestID: resp.Header.Get("x-request-id")}
	// 滚动理解旧图片消耗的用量与本次请求一起计费，包括断流和失败的返回路径。
	defer func() { addOpenAIUsage(&result.Usage, digestUsage) }()
	if stream {
		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-cache")
		c.Header("X-Accel-Buffering", "no")
	}
	scanner := newOpenAISSEReadPump(converted, 16<<20)
	defer scanner.Close()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	keepalive := func() {
		if stream && ctx.Err() == nil {
			_, _ = c.Writer.WriteString(": keepalive\n\n")
			c.Writer.Flush()
		}
	}
	var completed []byte
	var upstreamFailure *basispoints.UpstreamFailure
	var bridgeFailure *basispoints.BridgeFailure
	terminal := ""
	terminalSuccessful := false
	cacheCreationAsInput := account.IsExcelBPSCacheCreationAsInputEnabled()
	for scanner.Next(ctx, 0, heartbeat.C, keepalive) {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			payload := []byte(strings.TrimPrefix(line, "data: "))
			kind := gjson.GetBytes(payload, "type").String()
			s.parseSSEUsageBytes(payload, &result.Usage)
			if cacheCreationAsInput {
				payload, err = excelBPSDownstreamUsage(payload)
				if err != nil {
					return fail(http.StatusBadGateway, "basispoints_usage_invalid", "Excel BPS usage could not be normalized")
				}
				line = "data: " + string(payload)
			}
			if result.FirstTokenMs == nil && (kind == "response.output_text.delta" || kind == "response.output_item.added") {
				ms := int(time.Since(start).Milliseconds())
				result.FirstTokenMs = &ms
			}
			switch kind {
			case "response.completed", "response.failed", "response.cancelled", "response.incomplete", "error":
				bridgeFailure = basispoints.ParseBridgeFailure(payload)
				terminal = kind
				terminalSuccessful = IsSuccessfulStreamTerminal(payload)
				completed = []byte(gjson.GetBytes(payload, "response").Raw)
				result.ResponseID = gjson.GetBytes(payload, "response.id").String()
				result.UpstreamResponseModel = gjson.GetBytes(payload, "response.model").String()
				upstreamFailure = basispoints.ParseUpstreamFailure(payload)
				if bridgeFailure != nil {
					setOpsUpstreamError(c, resp.StatusCode, "", "")
					appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
						Platform: account.Platform, AccountID: account.ID, AccountName: account.Name,
						ProxyID: opsUpstreamProxyID(account), ProxyName: opsUpstreamProxyName(account),
						UpstreamStatusCode: resp.StatusCode, UpstreamRequestID: resp.Header.Get("x-request-id"),
						UpstreamURL: basispoints.ResponsesURL, Kind: "bridge_error", Stage: bridgeFailure.FailureStage,
						Reason: bridgeFailure.RepairSkippedReason, Message: bridgeFailure.Message,
					})
					MarkOpsStreamErrorValue(c, OpsStreamError{
						ErrType: "server_error", Code: "basispoints_protocol_error", Message: bridgeFailure.Message,
						IntendedStatus: http.StatusBadGateway, CountTowardsSLA: true, NonStream: !stream,
						BridgeFailure: bridgeFailure,
					})
				}
				if upstreamFailure != nil {
					// Preserve the actual HTTP status separately from the event's
					// semantic status. An accepted generation is never replayed.
					setOpsUpstreamError(c, resp.StatusCode, upstreamFailure.Message, "")
					MarkOpsStreamErrorValue(c, OpsStreamError{
						ErrType: upstreamFailure.Type, Code: upstreamFailure.Code, Message: upstreamFailure.Message,
						IntendedStatus: upstreamFailure.Status, CountTowardsSLA: true, NonStream: !stream,
					})
					if upstreamFailure.Status == http.StatusTooManyRequests && !isQualityObservation(ctx) {
						s.coolDownExcelBPS(ctx, account, resp.Header.Get("Retry-After"))
					}
				}
			}
		}
		if stream {
			if _, err = c.Writer.WriteString(line + "\n"); err != nil {
				result.ClientDisconnect = true
				if isExcelBPSClientCancellation(c, c.Request.Context().Err()) {
					MarkOpsClientCancellation(c, stream)
				}
				result.Duration = time.Since(start)
				return result, err
			}
			if line == "" {
				c.Writer.Flush()
			}
		}
	}
	result.Duration = time.Since(start)
	result.UpstreamTerminalEvent = terminal
	if err = scanner.Err(); err != nil || terminal == "" {
		if ctx.Err() != nil {
			if isExcelBPSClientCancellation(c, ctx.Err()) {
				MarkOpsClientCancellation(c, stream)
			}
			result.ClientDisconnect = true
			return result, ctx.Err()
		}
		streamErr := err
		if streamErr == nil {
			streamErr = errors.New("stream ended before terminal event")
		}
		s.recordOpenAIProxyStreamDisconnect(account, streamErr, result.RequestID, resp)
		recordExcelBPSTransportFailure(ctx, c, account, scope, proxyURL, err, "stream", c.GetInt("excel_bps_upstream_attempt"), false, resp)
		MarkOpsStreamError(c, "basispoints_stream_incomplete", "Excel BPS stream ended before completion", http.StatusBadGateway)
		MarkResponseCommitted(c)
		if stream {
			_, _ = c.Writer.WriteString("event: response.failed\ndata: {\"type\":\"response.failed\",\"response\":{\"status\":\"failed\",\"error\":{\"type\":\"server_error\",\"code\":\"basispoints_stream_incomplete\",\"message\":\"Upstream stream ended before completion\"}}}\n\n")
			c.Writer.Flush()
		} else {
			c.JSON(502, gin.H{"error": gin.H{"type": "server_error", "code": "basispoints_stream_incomplete", "message": "Excel BPS stream ended before completion"}})
		}
		if rateLimitedAfterOutput.Load() {
			return result, errExcelBPSRateLimitedAfterOutput
		}
		return result, fmt.Errorf("excel BPS stream incomplete")
	}
	s.clearOpenAIProxyStreamDisconnect(account, resp)
	if terminal != "response.completed" {
		MarkResponseCommitted(c)
	}
	if !stream {
		if upstreamFailure != nil {
			if StopOpenAICompactSSEKeepaliveCommitted(c) {
				writeOpenAICompactSSEFailureMessage(c, upstreamFailure.Status, upstreamFailure.Code, upstreamFailure.Message)
			} else {
				c.JSON(upstreamFailure.Status, gin.H{"error": upstreamFailure.Details()})
			}
		} else if terminal != "response.completed" {
			message := "Excel BPS did not complete the response"
			detail := map[string]any{"code": "basispoints_protocol_error", "message": message}
			if bridgeFailure != nil {
				detail = bridgeFailure.Details()
				message = bridgeFailure.Message
			}
			if StopOpenAICompactSSEKeepaliveCommitted(c) {
				writeOpenAICompactSSEFailureMessage(c, http.StatusBadGateway, "basispoints_protocol_error", message)
			} else {
				c.JSON(http.StatusBadGateway, gin.H{"error": detail})
			}
		} else {
			c.Data(200, "application/json", completed)
		}
	}
	if terminal != "response.completed" {
		if rateLimitedAfterOutput.Load() {
			return result, errExcelBPSRateLimitedAfterOutput
		}
		if upstreamFailure != nil {
			return result, upstreamFailure
		}
		return result, fmt.Errorf("excel BPS terminal: %s", terminal)
	}
	s.bindHTTPResponseAccount(ctx, c, account, result.ResponseID)
	if stream && terminalSuccessful && !result.ClientDisconnect {
		MarkOpsStreamCompleted(c, account.ID)
	}
	return result, nil
}

var excelBPSBearerPattern = regexp.MustCompile(`(?i)\bBearer\s+[^\s"',;<>]+`)
var excelBPSURLCredentialsPattern = regexp.MustCompile(`(https?://)[^/\s@]+@`)
var excelBPSAttachmentIDPattern = regexp.MustCompile(`\bfile-[A-Za-z0-9_-]+`)
var excelBPSImageCapabilityPattern = regexp.MustCompile(`/api/bps-images/[A-Za-z0-9_-]+`)

func excelBPSSanitizeErrorBody(raw, token string, account *Account) string {
	if !json.Valid([]byte(raw)) {
		return ""
	}
	secrets := append([]string{token}, excelBPSAccountSecrets(account)...)
	fields := make(map[string]string)
	for _, key := range []string{"message", "code", "type", "param"} {
		value := gjson.Get(raw, "error."+key)
		if value.Type != gjson.String {
			continue
		}
		clean := value.String()
		for _, secret := range secrets {
			if secret != "" {
				clean = strings.ReplaceAll(clean, secret, "[redacted]")
			}
		}
		clean = excelBPSBearerPattern.ReplaceAllString(clean, "Bearer [redacted]")
		clean = excelBPSURLCredentialsPattern.ReplaceAllString(clean, "${1}[redacted]@")
		clean = excelBPSImageCapabilityPattern.ReplaceAllString(clean, "/api/bps-images/[redacted]")
		clean = excelBPSAttachmentIDPattern.ReplaceAllString(clean, "file-[redacted]")
		clean = sanitizeUpstreamErrorMessage(clean)
		fields[key] = truncateString(logredact.RedactText(clean, "authorization", "api_key", "apikey", "token", "secret", "key", "cookie", "ticket", "recovery_ticket"), 2048)
	}
	encoded, _ := json.Marshal(map[string]any{"error": fields})
	return string(encoded)
}

func excelBPSAccountSecrets(account *Account) []string {
	var secrets []string
	for _, key := range []string{"access_token", "refresh_token", "id_token", "api_key", "session_key", "cookie"} {
		if value := account.GetCredential(key); value != "" {
			secrets = append(secrets, value)
		}
	}
	if account.Proxy != nil && account.Proxy.Password != "" {
		secrets = append(secrets, account.Proxy.Password)
	}
	return secrets
}

// Explicit conversation identity remains sticky. Anonymous requests get a
// request-local identity reused across internal retries, never across callers.
func resolveExcelBPSIdentity(c *gin.Context, body []byte, apiKeyID int64, managed bool) (string, bool) {
	if identity, _ := resolveOpenAIWSExecutionScope(c, body, apiKeyID); identity != "" {
		return identity, false
	}
	if !managed {
		return "", false
	}
	const key = "excel_bps_transient_identity"
	if identity := c.GetString(key); identity != "" {
		return identity, true
	}
	identity := uuid.NewString()
	c.Set(key, identity)
	return identity, true
}
