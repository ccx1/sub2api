package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/util/responseheaders"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

func (s *OpenAIGatewayService) forwardOpenAIWSV2(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	reqBody map[string]any,
	clientPromptCacheKey string,
	executionScope string,
	token string,
	decision OpenAIWSProtocolDecision,
	isCodexCLI bool,
	reqStream bool,
	originalModel string,
	mappedModel string,
	startTime time.Time,
	attempt int,
	lastFailureReason string,
	agentTaskRecoveryTried *bool,
) (returnResult *OpenAIForwardResult, returnErr error) {
	if c != nil && c.Request != nil {
		requestContext := c.Request.Context()
		defer func() {
			// attempt 释放会取消其 business child，handler 换号仍必须观察原请求生命周期。
			c.Request = c.Request.WithContext(requestContext)
		}()
	}
	ctx = astraBorrowingForwardContext(ctx, account)
	if AstraBorrowingRequiredFromContext(ctx) && codexWSAnchorFromContext(ctx) == nil {
		return nil, errors.New("astra_ws_anchor_required")
	}
	ctx = WithRegionalEgressBypassForAccount(ctx, account)
	if anchor := codexWSAnchorFromContext(ctx); anchor != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, anchor.expires)
		defer cancel()
	}
	if s == nil || account == nil {
		return nil, wrapOpenAIWSFallback("invalid_state", errors.New("service or account is nil"))
	}
	ctx, businessDrainCtx, releaseBusiness, holdErr := s.beginCodexTicketBusinessDrainHold(ctx, account)
	if holdErr != nil {
		return nil, holdErr
	}
	defer releaseBusiness()
	responseModelObserver := &upstreamResponseModelObserver{}

	wsURL, err := s.buildOpenAIResponsesWSURL(account)
	if err != nil {
		return nil, wrapOpenAIWSFallback("build_ws_url", err)
	}
	wsHost := "-"
	wsPath := "-"
	if parsed, parseErr := url.Parse(wsURL); parseErr == nil && parsed != nil {
		if h := strings.TrimSpace(parsed.Host); h != "" {
			wsHost = normalizeOpenAIWSLogValue(h)
		}
		if p := strings.TrimSpace(parsed.Path); p != "" {
			wsPath = normalizeOpenAIWSLogValue(p)
		}
	}
	logOpenAIWSModeDebug(
		"dial_target account_id=%d account_type=%s ws_host=%s ws_path=%s",
		account.ID,
		account.Type,
		wsHost,
		wsPath,
	)

	payload := s.buildOpenAIWSCreatePayload(reqBody, account)
	accelerateHTTPSSE := decision.Reason == openAIOAuthWSSSEAccelerationReason
	if codexRequestStrategyConnectionScope(ctx) == "" {
		ctx = withCodexRequestStrategyConnectionScope(ctx, CodexRequestStrategyScopeDedicated)
	}
	strategyApplied, err := s.applyCodexRequestStrategy(ctx, payload, account, token)
	if err != nil {
		return nil, wrapOpenAIWSFallback("request_strategy", err)
	}
	payloadStrategy, removedKeys := applyOpenAIWSRetryPayloadStrategy(payload, attempt)
	turnState := ""
	turnMetadata := ""
	if c != nil && c.Request != nil {
		turnState = strings.TrimSpace(c.GetHeader(openAIWSTurnStateHeader))
		turnMetadata = strings.TrimSpace(c.GetHeader(openAIWSTurnMetadataHeader))
	}
	setOpenAIWSTurnMetadata(payload, turnMetadata)
	applyStagedCodexFingerprintClientMetadata(c, account, payload)
	if err := validateMode1StagedRequest(c, account, payloadAsJSONBytes(payload)); err != nil {
		return nil, err
	}
	previousResponseID := openAIWSPayloadString(payload, "previous_response_id")
	previousResponseIDKind := ClassifyOpenAIPreviousResponseIDKind(previousResponseID)
	promptCacheKey := strings.TrimSpace(clientPromptCacheKey)
	if promptCacheKey == "" {
		// Fingerprint convergence may inject a default key when the client did
		// not send one; retain that fallback without replacing an explicit raw key.
		promptCacheKey = openAIWSPayloadString(payload, "prompt_cache_key")
	}
	_, hasTools := payload["tools"]
	debugEnabled := isOpenAIWSModeDebugEnabled()
	payloadBytes := -1
	resolvePayloadBytes := func() int {
		if payloadBytes >= 0 {
			return payloadBytes
		}
		payloadBytes = len(payloadAsJSONBytes(payload))
		return payloadBytes
	}
	streamValue := "-"
	if raw, ok := payload["stream"]; ok {
		streamValue = normalizeOpenAIWSLogValue(strings.TrimSpace(fmt.Sprintf("%v", raw)))
	}
	payloadEventType := openAIWSPayloadString(payload, "type")
	if payloadEventType == "" {
		payloadEventType = "response.create"
	}
	if s.shouldEmitOpenAIWSPayloadSchema(attempt) {
		logOpenAIWSModeInfo(
			"[debug] payload_schema account_id=%d attempt=%d event=%s payload_keys=%s payload_bytes=%d payload_key_sizes=%s input_summary=%s stream=%s payload_strategy=%s removed_keys=%s has_previous_response_id=%v has_prompt_cache_key=%v has_tools=%v",
			account.ID,
			attempt,
			payloadEventType,
			normalizeOpenAIWSLogValue(strings.Join(sortedKeys(payload), ",")),
			resolvePayloadBytes(),
			normalizeOpenAIWSLogValue(summarizeOpenAIWSPayloadKeySizes(payload, openAIWSPayloadKeySizeTopN)),
			normalizeOpenAIWSLogValue(summarizeOpenAIWSInput(payload["input"])),
			streamValue,
			normalizeOpenAIWSLogValue(payloadStrategy),
			normalizeOpenAIWSLogValue(strings.Join(removedKeys, ",")),
			previousResponseID != "",
			promptCacheKey != "",
			hasTools,
		)
	}

	stateStore := s.getOpenAIWSStateStore()
	groupID, enforceGroup := openAITurnAdmissionGroupFromContext(c)
	sessionHash := s.GenerateSessionHash(c, nil)
	if sessionHash == "" {
		var legacySessionHash string
		sessionHash, legacySessionHash = openAIWSSessionHashesFromID(promptCacheKey)
		attachOpenAILegacySessionHashToGin(c, legacySessionHash)
	}
	// 与 WS 接入路径共用执行作用域：codex 多智能体共用 session-id，turn state 与
	// store=false 的连接绑定必须按线程隔离，同一线程在两条路径之间也才能共享状态。
	// 作用域由 Forward 从改写前的原始请求算出后传入，reqBody 此时已带账号 namespace。
	if executionScope = strings.TrimSpace(executionScope); executionScope != "" {
		sessionHash = executionScope
	}
	if turnState == "" && stateStore != nil && sessionHash != "" {
		if savedTurnState, ok := stateStore.GetSessionTurnState(groupID, sessionHash); ok {
			turnState = savedTurnState
		}
	}
	preferredConnID := ""
	if stateStore != nil && previousResponseID != "" {
		if connID, ok := stateStore.GetResponseConn(previousResponseID); ok {
			preferredConnID = connID
		}
	}
	storeDisabled := s.isOpenAIWSStoreDisabledInRequest(reqBody, account)
	if stateStore != nil && storeDisabled && previousResponseID == "" && sessionHash != "" {
		if connID, ok := stateStore.GetSessionConn(groupID, sessionHash); ok {
			preferredConnID = connID
		}
	}
	anchor := codexWSAnchorFromContext(ctx)
	if err := s.validateAstraPinnedWSRoute(ctx, account.ID, anchor); err != nil {
		return nil, err
	}
	if anchor != nil && anchor.previousID != "" {
		preferredConnID = anchor.connID
	}
	storeDisabledConnMode := s.openAIWSStoreDisabledConnMode()
	forceNewConnByPolicy := shouldForceNewConnOnStoreDisabled(storeDisabledConnMode, lastFailureReason)
	forceNewConn := strategyApplied || (forceNewConnByPolicy && storeDisabled && previousResponseID == "" && sessionHash != "" && preferredConnID == "")
	if anchor != nil && anchor.connID != "" {
		forceNewConn = false
	}
	var ticketReceipt *openAICodexTicketWSReceipt
	wsHeaders, sessionResolution, buildHdrErr := s.buildOpenAIWSHeaders(
		ctx,
		c,
		account,
		token,
		decision,
		isCodexCLI,
		turnState,
		turnMetadata,
		promptCacheKey,
		openAIWSPayloadString(payload, "model"),
		openAIWSPayloadString(payload, "service_tier"),
		&ticketReceipt,
	)
	if buildHdrErr != nil {
		return nil, fmt.Errorf("build ws headers: %w", buildHdrErr)
	}
	if anchor != nil && anchor.cookie != "" {
		replaceCodexWSAnchorCookie(wsHeaders, anchor.cookie)
	}
	logOpenAIWSModeDebug(
		"acquire_start account_id=%d account_type=%s transport=%s preferred_conn_id=%s has_previous_response_id=%v session_hash=%s has_turn_state=%v turn_state_len=%d has_turn_metadata=%v turn_metadata_len=%d store_disabled=%v store_disabled_conn_mode=%s retry_last_reason=%s force_new_conn=%v header_user_agent=%s header_openai_beta=%s header_originator=%s header_accept_language=%s header_session_id=%s header_conversation_id=%s session_id_source=%s conversation_id_source=%s has_prompt_cache_key=%v has_chatgpt_account_id=%v has_authorization=%v has_session_id=%v has_conversation_id=%v proxy_enabled=%v",
		account.ID,
		account.Type,
		normalizeOpenAIWSLogValue(string(decision.Transport)),
		truncateOpenAIWSLogValue(preferredConnID, openAIWSIDValueMaxLen),
		previousResponseID != "",
		truncateOpenAIWSLogValue(sessionHash, 12),
		turnState != "",
		len(turnState),
		turnMetadata != "",
		len(turnMetadata),
		storeDisabled,
		normalizeOpenAIWSLogValue(storeDisabledConnMode),
		truncateOpenAIWSLogValue(lastFailureReason, openAIWSLogValueMaxLen),
		forceNewConn,
		openAIWSHeaderValueForLog(wsHeaders, "user-agent"),
		openAIWSHeaderValueForLog(wsHeaders, "openai-beta"),
		openAIWSHeaderValueForLog(wsHeaders, "originator"),
		openAIWSHeaderValueForLog(wsHeaders, "accept-language"),
		openAIWSHeaderValueForLog(wsHeaders, "session_id"),
		openAIWSHeaderValueForLog(wsHeaders, "conversation_id"),
		normalizeOpenAIWSLogValue(sessionResolution.SessionSource),
		normalizeOpenAIWSLogValue(sessionResolution.ConversationSource),
		promptCacheKey != "",
		hasOpenAIWSHeader(wsHeaders, "chatgpt-account-id"),
		hasOpenAIWSHeader(wsHeaders, "authorization"),
		hasOpenAIWSHeader(wsHeaders, "session_id"),
		hasOpenAIWSHeader(wsHeaders, "conversation_id"),
		account.ProxyID != nil && account.Proxy != nil,
	)

	acquireCtx, acquireCancel := context.WithTimeout(ctx, s.openAIWSAcquireTimeout())
	defer acquireCancel()
	validateBorrowedHandshake := anchor != nil && s.cfg.AstraRouting(ctx).CookiePool.RotateNodes

	acquireReq := openAIWSAcquireRequest{
		Account:            account,
		WSURL:              wsURL,
		Headers:            wsHeaders,
		CodexTicketReceipt: ticketReceipt,
		HeadersFactory: func(factoryCtx context.Context, headers http.Header) (http.Header, error) {
			if _, err := s.admitOpenAITurnWithGroup(factoryCtx, account, mappedModel, groupID, enforceGroup); err != nil {
				s.invalidateOpenAIWSTurnStateAfterAdmissionFailure(
					factoryCtx,
					groupID,
					sessionHash,
					previousResponseID,
					account.ID,
					err,
				)
				return nil, err
			}
			// 票据已在构建握手头时按快照注入（CodexTicketReceipt），这里只做发送前准入复核。
			if err := s.validateAstraWSHandshakeRoute(factoryCtx, account.ID, anchor, validateBorrowedHandshake); err != nil {
				return nil, err
			}
			if anchor != nil && anchor.cookie != "" {
				replaceCodexWSAnchorCookie(headers, anchor.cookie)
			}
			return s.refreshOpenAIAgentIdentityHeaders(factoryCtx, account, headers)
		},
		BindHandshake: func(headers http.Header) *openAIWSTurnBinding {
			return s.bindOpenAIWSHandshake(account, mappedModel, headers)
		},
		CheckBinding: func(checkCtx context.Context, b *openAIWSTurnBinding) error {
			latest, err := s.admitOpenAITurnWithGroup(checkCtx, account, mappedModel, groupID, enforceGroup)
			if err != nil {
				s.invalidateOpenAIWSTurnStateAfterAdmissionFailure(
					checkCtx,
					groupID,
					sessionHash,
					previousResponseID,
					account.ID,
					err,
				)
				return err
			}
			if err := s.checkOpenAIWSBinding(latest, mappedModel, b); err != nil {
				s.invalidateOpenAIWSTurnStateAfterAdmissionFailure(
					checkCtx,
					groupID,
					sessionHash,
					previousResponseID,
					account.ID,
					err,
				)
				return err
			}
			return nil
		},
		PreferredConnID:    preferredConnID,
		ForceNewConn:       forceNewConn || (anchor != nil && anchor.connID == ""),
		ForcePreferredConn: anchor != nil && anchor.connID != "",
		ProxyURL:           resolveAccountProxyURL(account),
	}
	if anchor != nil {
		acquireReq.AnchorScope = anchor.scope
		if anchor.connID != "" {
			acquireReq.ProxyURL = anchor.proxyURL
		}
	}
	strategyScope := codexRequestStrategyConnectionScope(ctx)
	if strategyScope == "" {
		strategyScope = CodexRequestStrategyScopeDedicated
	}
	s.applyCodexRouteManagementPolicy(ctx, strategyScope, &acquireReq)
	if anchor != nil && anchor.connID == "" {
		replaceTicketCookie := true
		if s.cfg != nil {
			replaceTicketCookie = s.cfg.AstraRouting(ctx).CookiePool.ReplaceTicketCookieEnabled()
		}
		if ticketReceipt != nil && ticketReceipt.ticket.usesCookies() && replaceTicketCookie {
			return nil, errors.New("astra_ticket_route_incompatible")
		}
		if pool, ok := s.httpUpstream.(interface {
			CodexGatewayPinWSRequest(context.Context, http.Header, string, int64, int) (string, string, func(), error)
		}); ok {
			route, proxyURL, release, routeErr := pool.CodexGatewayPinWSRequest(ctx, wsHeaders, acquireReq.ProxyURL, account.ID, account.Concurrency)
			if release != nil {
				defer release()
			}
			if routeErr != nil {
				return nil, s.astraRouteFailover(ctx, account, routeErr)
			}
			acquireReq.ProxyURL = proxyURL
			anchor.cookie = route
			if route != "" {
				replaceCodexWSAnchorCookie(wsHeaders, route)
			}
		}
		anchor.proxyURL = acquireReq.ProxyURL
	}
	if AstraBorrowingRequiredFromContext(ctx) && (anchor == nil || anchor.cookie == "") {
		return nil, errors.New("astra_ws_anchor_required")
	}
	s.applyAstraWSBorrowedEgress(ctx, anchor, &acquireReq)
	defer func() {
		if errors.Is(returnErr, errOpenAIWSRouteAffinityUnavailable) {
			model := canonicalOpenAIAccountSchedulingModel(account, originalModel)
			s.pauseOpenAIModelForRouteAffinity(ctx, account, model, acquireReq.RouteFailureCooldownSeconds)
			returnErr = wrapOpenAIWSFallback(openAIWSRouteAffinityUnavailableReason, returnErr)
		}
	}()
	lease, err := s.getOpenAIWSConnPool().Acquire(acquireCtx, acquireReq)
	if err != nil {
		// 仅在握手尚未建立且调用方可能回退到 HTTP 时传递本次领取的票。
		// 成功建立 WS 或已写出响应后不泄漏到其它传输路径。
		if c != nil && ticketReceipt != nil {
			c.Set("openai_ws_sse_ticket_reuse", &openAICodexTicketReceipt{
				account: ticketReceipt.account,
				ticket:  ticketReceipt.ticket,
				claimed: ticketReceipt.claimed,
				config:  ticketReceipt.config,
				service: ticketReceipt.service,
			})
		}
		if IsOpenAITurnAdmissionError(err) {
			return nil, err
		}
		var agentDialErr *openAIWSDialError
		if s.isAgentIdentityAccount(ctx, account) && errors.As(err, &agentDialErr) && isAgentIdentityTaskInvalidWSDialError(agentDialErr) && agentTaskRecoveryTried != nil && !*agentTaskRecoveryTried {
			*agentTaskRecoveryTried = true
			if recoveryErr := s.recoverAgentIdentityTask(ctx, account, account.GetCredential("task_id")); recoveryErr != nil {
				return nil, fmt.Errorf("agent identity task recovery failed: %w", recoveryErr)
			}
			return nil, &agentIdentityTaskRecoveredError{}
		}
		dialStatus, dialClass, dialCloseStatus, dialCloseReason, dialRespServer, dialRespVia, dialRespCFRay, dialRespReqID := summarizeOpenAIWSDialError(err)
		logOpenAIWSModeInfo(
			"acquire_fail account_id=%d account_type=%s transport=%s reason=%s dial_status=%d dial_class=%s dial_close_status=%s dial_close_reason=%s dial_resp_server=%s dial_resp_via=%s dial_resp_cf_ray=%s dial_resp_x_request_id=%s cause=%s preferred_conn_id=%s force_new_conn=%v ws_host=%s ws_path=%s proxy_enabled=%v",
			account.ID,
			account.Type,
			normalizeOpenAIWSLogValue(string(decision.Transport)),
			normalizeOpenAIWSLogValue(classifyOpenAIWSAcquireError(err)),
			dialStatus,
			dialClass,
			dialCloseStatus,
			truncateOpenAIWSLogValue(dialCloseReason, openAIWSHeaderValueMaxLen),
			dialRespServer,
			dialRespVia,
			dialRespCFRay,
			dialRespReqID,
			truncateOpenAIWSLogValue(err.Error(), openAIWSLogValueMaxLen),
			truncateOpenAIWSLogValue(preferredConnID, openAIWSIDValueMaxLen),
			forceNewConn,
			wsHost,
			wsPath,
			account.ProxyID != nil && account.Proxy != nil,
		)
		var dialErr *openAIWSDialError
		// 仅握手拒绝证明尚未发送；账号绑定历史或已提交响应不能跨账号重放。
		if accelerateHTTPSSE && reqStream && ctx.Err() == nil && c != nil && c.Writer != nil &&
			!c.Writer.Written() && !IsResponseCommitted(c) && turnState == "" &&
			ctx.Value(openAIWSHandshakeReplayKey{}) == true &&
			OpenAIWSAgentRecoveryCanRetry(ctx) && !OpenAIAgentRecoveryNoReplay(ctx) && codexWSAnchorFromContext(ctx) == nil &&
			openAIWSHandshakePayloadPortable(payloadAsJSONBytes(payload)) &&
			errors.As(err, &dialErr) && dialErr != nil &&
			(isOpenAIExplicitAccountCredential401(dialErr.StatusCode, dialErr.ResponseHeaders, dialErr.ResponseBody) ||
				isOpenAIExplicitQuota429(dialErr.StatusCode, dialErr.ResponseHeaders, dialErr.ResponseBody)) {
			return nil, s.handleFailoverErrorResponsePassthrough(ctx,
				&http.Response{StatusCode: dialErr.StatusCode, Header: dialErr.ResponseHeaders},
				c, account, payloadAsJSONBytes(payload), dialErr.ResponseBody)
		}
		s.handleOpenAIWSDialTransientFailure(ctx, account, mappedModel, err)
		if errors.As(err, &dialErr) && dialErr != nil && dialErr.StatusCode == http.StatusTooManyRequests {
			s.persistOpenAIWSRateLimitSignal(ctx, account, dialErr.ResponseHeaders, nil, "rate_limit_exceeded", "rate_limit_error", strings.TrimSpace(err.Error()), mappedModel)
		}
		return nil, wrapOpenAIWSFallback(classifyOpenAIWSAcquireError(err), err)
	}
	// cleanExit 标记正常终态或尚未发送消息的本地拒绝，连接可安全归还复用。
	// 所有异常路径（读写错误、error 事件等）已在各自分支中提前调用 MarkBroken，
	// 因此 defer 中只需处理正常退出时不 MarkBroken 即可。
	cleanExit := false
	defer func() {
		if !cleanExit {
			lease.MarkBroken()
		}
		lease.Release()
	}()
	connID := strings.TrimSpace(lease.ConnID())
	if anchor != nil {
		anchor.connID = connID
		lease.conn.anchorUntilNano.Store(anchor.expires.UnixNano())
	}
	logOpenAIWSModeDebug(
		"connected account_id=%d account_type=%s transport=%s conn_id=%s conn_reused=%v conn_idle_ms=%d conn_age_ms=%d upstream_pings=%d conn_pick_ms=%d queue_wait_ms=%d has_previous_response_id=%v",
		account.ID,
		account.Type,
		normalizeOpenAIWSLogValue(string(decision.Transport)),
		connID,
		lease.Reused(),
		lease.IdleBefore().Milliseconds(),
		lease.AgeBefore().Milliseconds(),
		lease.UpstreamPingCount(),
		lease.ConnPickDuration().Milliseconds(),
		lease.QueueWaitDuration().Milliseconds(),
		previousResponseID != "",
	)
	if previousResponseID != "" {
		logOpenAIWSModeInfo(
			"continuation_probe account_id=%d account_type=%s conn_id=%s previous_response_id=%s previous_response_id_kind=%s preferred_conn_id=%s conn_reused=%v store_disabled=%v session_hash=%s header_session_id=%s header_conversation_id=%s session_id_source=%s conversation_id_source=%s has_turn_state=%v turn_state_len=%d has_prompt_cache_key=%v",
			account.ID,
			account.Type,
			truncateOpenAIWSLogValue(connID, openAIWSIDValueMaxLen),
			truncateOpenAIWSLogValue(previousResponseID, openAIWSIDValueMaxLen),
			normalizeOpenAIWSLogValue(previousResponseIDKind),
			truncateOpenAIWSLogValue(preferredConnID, openAIWSIDValueMaxLen),
			lease.Reused(),
			storeDisabled,
			truncateOpenAIWSLogValue(sessionHash, 12),
			openAIWSHeaderValueForLog(wsHeaders, "session_id"),
			openAIWSHeaderValueForLog(wsHeaders, "conversation_id"),
			normalizeOpenAIWSLogValue(sessionResolution.SessionSource),
			normalizeOpenAIWSLogValue(sessionResolution.ConversationSource),
			turnState != "",
			len(turnState),
			promptCacheKey != "",
		)
	}
	if c != nil {
		SetOpsLatencyMs(c, OpsOpenAIWSConnPickMsKey, lease.ConnPickDuration().Milliseconds())
		SetOpsLatencyMs(c, OpsOpenAIWSQueueWaitMsKey, lease.QueueWaitDuration().Milliseconds())
		c.Set(OpsOpenAIWSConnReusedKey, lease.Reused())
		if connID != "" {
			c.Set(OpsOpenAIWSConnIDKey, connID)
		}
	}

	ticketReceipt = confirmedOpenAICodexTicketWSReceipt(ticketReceipt, lease)
	ticketWatchdog := ticketReceipt.watch(ctx, s, openAIWSPayloadString(payload, "model"))
	handshakeTurnState := strings.TrimSpace(lease.HandshakeHeader(openAIWSTurnStateHeader))
	logOpenAIWSModeDebug(
		"handshake account_id=%d conn_id=%s has_turn_state=%v turn_state_len=%d",
		account.ID,
		connID,
		handshakeTurnState != "",
		len(handshakeTurnState),
	)
	publishHandshakeTurnState := func() {
		if handshakeTurnState == "" {
			return
		}
		if stateStore != nil && sessionHash != "" {
			stateStore.BindSessionTurnState(groupID, sessionHash, handshakeTurnState, s.openAIWSSessionStickyTTL())
		}
		if c != nil {
			c.Header(http.CanonicalHeaderKey(openAIWSTurnStateHeader), handshakeTurnState)
		}
	}
	if !accelerateHTTPSSE || !reqStream {
		publishHandshakeTurnState()
	}

	if err := s.validateAstraSchedulingWSProxy(ctx, account, anchor); err != nil {
		lease.MarkBroken()
		return nil, err
	}
	checkBeforeWrite := func() error {
		latest, err := s.admitOpenAITurn(ctx, c, account, mappedModel)
		if err == nil {
			err = s.checkOpenAIWSBinding(latest, mappedModel, lease.conn.turnBinding)
		}
		if err != nil {
			s.invalidateOpenAIWSTurnStateAfterAdmissionFailure(
				ctx,
				groupID,
				sessionHash,
				previousResponseID,
				account.ID,
				err,
			)
			lease.MarkBroken()
		}
		return err
	}
	if err := checkBeforeWrite(); err != nil {
		return nil, err
	}
	if err := s.performOpenAIWSGeneratePrewarm(
		ctx,
		lease,
		decision,
		payload,
		previousResponseID,
		reqBody,
		account,
		stateStore,
		groupID,
	); err != nil {
		var modelErr *openAIWSModelRejectionError
		if errors.As(err, &modelErr) {
			if wsHeaders.Get(openAIWSTurnStateHeader) == "" && openAIWSModelFailureCanReplay(ctx, payloadAsJSONBytes(payload)) {
				return nil, s.newOpenAIWSModelFailoverError(account, modelErr.payload)
			}
			c.Data(openAIWSModelFailureStatus(account, modelErr.payload), "application/json", modelErr.payload)
			return nil, err
		}
		if errors.Is(err, errOpenAIWSSSEPayloadTooLarge) {
			cleanExit = true
		}
		return nil, err
	}

	if err := checkBeforeWrite(); err != nil {
		return nil, err
	}
	wirePayload, rewriteErr := s.rewriteOpenAIRequestTimezonePayload(ctx, payloadAsJSONBytes(payload), account)
	if rewriteErr != nil {
		return nil, wrapOpenAIWSFallback("rewrite_request_timezone", rewriteErr)
	}
	if accelerateHTTPSSE {
		payloadBytes = len(wirePayload) + 1
		if int64(payloadBytes) > s.openAIWSSSEMaxPayloadBytes() {
			cleanExit = true
			return nil, errOpenAIWSSSEPayloadTooLarge
		}
	}
	if err := CheckUpstreamModeration(ctx, c, account); err != nil {
		return nil, err
	}
	if err := s.checkAPIKeyLongContextBeforeSend(ctx, c, wirePayload, originalModel); err != nil {
		return nil, err
	}
	agentFinish := func(bool) {}
	if recovery := openAIAgentRecoveryFromContext(ctx); recovery != nil {
		logical := *recovery
		logical.httpResponsePointer = false
		ctx = context.WithValue(ctx, openAIAgentRecoveryContextKey{}, &logical)
		c.Request = c.Request.WithContext(ctx)
		synthetic, requestErr := http.NewRequest(http.MethodPost, wsURL+"#sse-ws-v2", bytes.NewReader(wirePayload))
		if requestErr != nil {
			return nil, requestErr
		}
		synthetic.Header = cloneHeader(lease.conn.agentRecoveryHeaders)
		var recoveryErr error
		agentFinish, recoveryErr = s.prepareOpenAIAgentRecoveryAttempt(ctx, account, synthetic)
		if recoveryErr != nil {
			return nil, recoveryErr
		}
	}
	defer agentFinish(false)
	if err := s.acquireOpenAIRPMForSend(ctx, account); err != nil {
		return nil, err
	}
	if err := lease.WriteJSONWithContextTimeout(ctx, json.RawMessage(wirePayload), s.openAIWSWriteTimeout()); err != nil {
		reportRandomProxyWSFailure(ctx, account, s.accountRepo, err)
		lease.MarkBroken()
		logOpenAIWSModeInfo(
			"write_request_fail account_id=%d conn_id=%s cause=%s payload_bytes=%d",
			account.ID,
			connID,
			truncateOpenAIWSLogValue(err.Error(), openAIWSLogValueMaxLen),
			resolvePayloadBytes(),
		)
		return nil, wrapOpenAIWSFallback("write_request", err)
	}
	RecordRandomProxyUsage(ctx, account, s.accountRepo)
	if debugEnabled {
		logOpenAIWSModeDebug(
			"write_request_sent account_id=%d conn_id=%s stream=%v payload_bytes=%d previous_response_id=%s",
			account.ID,
			connID,
			reqStream,
			resolvePayloadBytes(),
			truncateOpenAIWSLogValue(previousResponseID, openAIWSIDValueMaxLen),
		)
	}

	usage := &OpenAIUsage{}
	imageCounter := newOpenAIImageOutputCounter()
	var firstTokenMs *int
	responseID := ""
	var finalResponse []byte
	wroteDownstream := false
	needModelReplace := originalModel != mappedModel
	var mappedModelBytes []byte
	if needModelReplace && mappedModel != "" {
		mappedModelBytes = []byte(mappedModel)
	}
	bufferedStreamEvents := make([][]byte, 0, 4)
	flushEarlyEvents := reqStream && decision.Reason == openAIOAuthWSSSEAccelerationReason
	bufferedControlMetadataBytes := 0
	eventCount := 0
	nextSequenceNumber := int64(0)
	tokenEventCount := 0
	terminalEventCount := 0
	bufferedEventCount := 0
	flushedBufferedEventCount := 0
	firstEventType := ""
	lastEventType := ""
	upstreamTerminalEvent := ""
	clientDisconnected := false
	clientDisconnectDrainStartedAt := time.Time{}
	readTimeout := s.openAIWSReadTimeout()
	upstreamReadCtx := ctx
	upstreamReadDetached := false
	clientRequestCanceled := func() bool {
		return ctx != nil && errors.Is(ctx.Err(), context.Canceled) && !errors.Is(context.Cause(businessDrainCtx), ErrCodexTicketBusinessHoldLost)
	}
	markClientDisconnected := func(cause string) {
		if clientDisconnected {
			return
		}
		clientDisconnected = true
		clientDisconnectDrainStartedAt = time.Now()
		if !upstreamReadDetached {
			upstreamReadCtx = businessDrainCtx
			upstreamReadDetached = true
		}
		logOpenAIWSModeInfo(
			"client_disconnected account_id=%d conn_id=%s cause=%s events=%d token_events=%d",
			account.ID,
			connID,
			cause,
			eventCount,
			tokenEventCount,
		)
	}
	markClientRequestCanceled := func() {
		if clientRequestCanceled() {
			markClientDisconnected("request_context_canceled")
		}
	}
	resultWithUsage := func() *OpenAIForwardResult {
		return &OpenAIForwardResult{
			RequestID:                     responseID,
			ResponseID:                    responseID,
			Usage:                         *usage,
			Model:                         originalModel,
			UpstreamModel:                 mappedModel,
			UpstreamResponseModel:         responseModelObserver.Model(),
			UpstreamResponseModelConflict: responseModelObserver.Conflict(),
			UpstreamResponseServiceTier:   responseModelObserver.ServiceTier(),
			ServiceTier:                   resolvedOpenAIUpstreamServiceTierFromObserver(responseModelObserver, extractOpenAIServiceTier(reqBody)),
			ReasoningEffort:               extractOpenAIReasoningEffort(reqBody, mappedModel, originalModel),
			Stream:                        reqStream,
			OpenAIWSMode:                  true,
			UpstreamTerminalEvent:         upstreamTerminalEvent,
			ResponseHeaders:               lease.HandshakeHeaders(),
			Duration:                      time.Since(startTime),
			FirstTokenMs:                  firstTokenMs,
			ClientDisconnect:              clientDisconnected,
		}
	}
	partialResultWithUsage := func() *OpenAIForwardResult {
		if !openAIUsageHasTokens(usage) && imageCounter.Count() == 0 {
			return nil
		}
		partial := resultWithUsage()
		partial.ObservedUsageOnError = true
		partial.ImageCount, partial.ImageOutputSizes = imageCounter.Count(), imageCounter.Sizes()
		return partial
	}

	var flusher http.Flusher
	if reqStream {
		if s.responseHeaderFilter != nil {
			responseheaders.WriteFilteredHeaders(c.Writer.Header(), http.Header{}, s.responseHeaderFilter)
		}
		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-cache")
		c.Header("Connection", "keep-alive")
		c.Header("X-Accel-Buffering", "no")
		defer func() {
			if !c.Writer.Written() {
				for _, name := range []string{"Content-Type", "Cache-Control", "Connection", "X-Accel-Buffering"} {
					c.Writer.Header().Del(name)
				}
			}
		}()
		f, ok := c.Writer.(http.Flusher)
		if !ok {
			lease.MarkBroken()
			return nil, wrapOpenAIWSFallback("streaming_not_supported", errors.New("streaming not supported"))
		}
		flusher = f
	}

	flushBatchSize := s.openAIWSEventFlushBatchSize()
	flushInterval := s.openAIWSEventFlushInterval()
	pendingFlushEvents := 0
	lastFlushAt := time.Now()
	flushStreamWriter := func(force bool) {
		if clientDisconnected || flusher == nil || pendingFlushEvents <= 0 {
			return
		}
		if !force && flushBatchSize > 1 && pendingFlushEvents < flushBatchSize {
			if flushInterval <= 0 || time.Since(lastFlushAt) < flushInterval {
				return
			}
		}
		flusher.Flush()
		pendingFlushEvents = 0
		lastFlushAt = time.Now()
	}
	emitStreamMessage := func(message []byte, forceFlush bool) {
		if clientDisconnected {
			return
		}
		if stripped, ok := stripOpenAISafetyReviewDetailsForClient(message); ok {
			message = stripped
		}
		if err := observeOpenAIAgentRecoveryOutput(c, message, true); err != nil {
			markClientDisconnected("recovery_store_unavailable")
			return
		}
		if accelerateHTTPSSE && !wroteDownstream {
			publishHandshakeTurnState()
		}
		frame := make([]byte, 0, len(message)+8)
		frame = append(frame, "data: "...)
		frame = append(frame, message...)
		frame = append(frame, '\n', '\n')
		n, wErr := c.Writer.Write(frame)
		if wErr == nil && n != len(frame) {
			wErr = io.ErrShortWrite
		}
		if wErr == nil {
			wroteDownstream = true
			pendingFlushEvents++
			flushStreamWriter(forceFlush)
			return
		}
		markClientDisconnected("downstream_write_error")
		logger.LegacyPrintf("service.openai_gateway", "[OpenAI WS Mode] client disconnected, continue draining upstream: account=%d", account.ID)
	}
	flushBufferedStreamEvents := func(reason string) {
		if len(bufferedStreamEvents) == 0 {
			return
		}
		flushed := len(bufferedStreamEvents)
		for _, buffered := range bufferedStreamEvents {
			emitStreamMessage(buffered, false)
		}
		bufferedStreamEvents = bufferedStreamEvents[:0]
		flushStreamWriter(true)
		flushedBufferedEventCount += flushed
		if debugEnabled {
			logOpenAIWSModeDebug(
				"buffer_flush account_id=%d conn_id=%s reason=%s flushed=%d total_flushed=%d client_disconnected=%v",
				account.ID,
				connID,
				truncateOpenAIWSLogValue(reason, openAIWSLogValueMaxLen),
				flushed,
				flushedBufferedEventCount,
				clientDisconnected,
			)
		}
	}

	// Keep per-read timeouts unchanged for connected clients. Once a client
	// disconnects, use the same timeout as a bounded total drain budget.
	var pendingJSONDocuments [][]byte

readLoop:
	for {
		markClientRequestCanceled()
		var message []byte
		var readErr error
		readUsedDetachedContext := upstreamReadDetached
		if len(pendingJSONDocuments) > 0 {
			message = pendingJSONDocuments[0]
			pendingJSONDocuments = pendingJSONDocuments[1:]
		} else {
			currentReadTimeout := readTimeout
			if clientDisconnected && !clientDisconnectDrainStartedAt.IsZero() {
				remaining := readTimeout - time.Since(clientDisconnectDrainStartedAt)
				if remaining <= 0 {
					lease.MarkBroken()
					break readLoop
				}
				if remaining < currentReadTimeout {
					currentReadTimeout = remaining
				}
			}
			message, readErr = lease.ReadMessageWithContextTimeout(upstreamReadCtx, currentReadTimeout)
			if readErr == nil {
				if documents, repaired := splitOpenAIConcatenatedJSONDocuments(message); repaired {
					logOpenAIWSModeInfo(
						"concatenated_json_repaired account_id=%d conn_id=%s documents=%d bytes=%d",
						account.ID,
						truncateOpenAIWSLogValue(connID, openAIWSIDValueMaxLen),
						len(documents),
						len(message),
					)
					message = documents[0]
					pendingJSONDocuments = append(pendingJSONDocuments, documents[1:]...)
				}
			}
		}
		if errors.Is(context.Cause(businessDrainCtx), ErrCodexTicketBusinessHoldLost) {
			lease.MarkBroken()
			return nil, ErrCodexTicketBusinessHoldLost
		}
		markClientRequestCanceled()
		if readErr == nil && !json.Valid(message) {
			eventType, _, _ := parseOpenAIWSEventEnvelope(message)
			if eventType == "" {
				eventType = "unknown"
			}
			lease.MarkBroken()
			logOpenAIWSModeInfo(
				"invalid_event_json account_id=%d conn_id=%s event_type=%s bytes=%d wrote_downstream=%v",
				account.ID,
				truncateOpenAIWSLogValue(connID, openAIWSIDValueMaxLen),
				truncateOpenAIWSLogValue(eventType, openAIWSLogValueMaxLen),
				len(message),
				wroteDownstream,
			)
			if !wroteDownstream {
				return nil, wrapOpenAIWSFallback("invalid_event_json", errors.New("upstream websocket returned malformed Responses event JSON"))
			}
			return nil, errors.New("upstream websocket returned malformed Responses event JSON after downstream output")
		}
		if readErr != nil {
			reportRandomProxyWSFailure(ctx, account, s.accountRepo, readErr)
			lease.MarkBroken()
			closeStatus, closeReason := summarizeOpenAIWSReadCloseError(readErr)
			logOpenAIWSModeInfo(
				"read_fail account_id=%d conn_id=%s wrote_downstream=%v close_status=%s close_reason=%s cause=%s events=%d token_events=%d terminal_events=%d buffered_pending=%d buffered_flushed=%d first_event=%s last_event=%s",
				account.ID,
				connID,
				wroteDownstream,
				closeStatus,
				closeReason,
				truncateOpenAIWSLogValue(openAIWSErrorForLog(readErr), openAIWSLogValueMaxLen),
				eventCount,
				tokenEventCount,
				terminalEventCount,
				len(bufferedStreamEvents),
				flushedBufferedEventCount,
				truncateOpenAIWSLogValue(firstEventType, openAIWSLogValueMaxLen),
				truncateOpenAIWSLogValue(lastEventType, openAIWSLogValueMaxLen),
			)
			if clientDisconnected {
				if !readUsedDetachedContext && errors.Is(readErr, context.Canceled) && clientRequestCanceled() {
					continue
				}
				break
			}
			if !wroteDownstream {
				return nil, wrapOpenAIWSFallback(classifyOpenAIWSReadFallbackReason(readErr), readErr)
			}
			setOpsUpstreamError(c, 0, sanitizeUpstreamErrorMessage(openAIWSErrorForLog(readErr)), "")
			return nil, fmt.Errorf("openai ws read event: %w", readErr)
		}
		ticketWatchdog.observe(message)
		if normalized, changed := normalizeCompletedImageGenerationStatus(message); changed {
			message = normalized
		}

		eventType, eventResponseID, responseField := parseOpenAIWSEventEnvelope(message)
		if eventType == "" {
			continue
		}
		responseModelObserver.ObserveOpenAI(message, eventType)
		eventCount++
		if sequence := gjson.GetBytes(message, "sequence_number"); sequence.Type == gjson.Number && sequence.Int() >= nextSequenceNumber {
			nextSequenceNumber = sequence.Int() + 1
		}
		if firstEventType == "" {
			firstEventType = eventType
		}
		lastEventType = eventType

		if responseID == "" && eventResponseID != "" {
			responseID = eventResponseID
		}

		isTokenEvent := isOpenAIWSTokenEvent(eventType)
		if isTokenEvent {
			tokenEventCount++
		}
		isTerminalEvent := isOpenAIWSTerminalEvent(eventType)
		if isTerminalEvent {
			terminalEventCount++
		}
		if firstTokenMs == nil && isTokenEvent {
			ms := int(time.Since(startTime).Milliseconds())
			firstTokenMs = &ms
		}
		if debugEnabled && shouldLogOpenAIWSEvent(eventCount, eventType) {
			logOpenAIWSModeDebug(
				"event_received account_id=%d conn_id=%s idx=%d type=%s bytes=%d token=%v terminal=%v buffered_pending=%d",
				account.ID,
				connID,
				eventCount,
				truncateOpenAIWSLogValue(eventType, openAIWSLogValueMaxLen),
				len(message),
				isTokenEvent,
				isTerminalEvent,
				len(bufferedStreamEvents),
			)
		}

		if !clientDisconnected {
			if needModelReplace && len(mappedModelBytes) > 0 && openAIWSEventMayContainModel(eventType) && bytes.Contains(message, mappedModelBytes) {
				message = replaceOpenAIWSMessageModel(message, mappedModel, originalModel)
			}
			if openAIWSEventMayContainToolCalls(eventType) && openAIWSMessageLikelyContainsToolCalls(message) {
				if corrected, changed := s.toolCorrector.CorrectToolCallsInSSEBytes(message); changed {
					message = corrected
				}
			}
			message = restoreCodexToolNamesFromContext(c, message)
		}
		if openAIWSMessageShouldParseUsage(eventType, message) {
			parseOpenAIWSResponseUsageFromCompletedEvent(message, usage)
		}
		imageCounter.AddSSEData(message)

		// Snapshot before this event is flushed or emitted. A failure frame itself
		// is not client output, so a before_stream rule must not see it as mid-stream.
		wsOutputStarted := wroteDownstream
		if eventType == "error" || eventType == "response.failed" {
			markOpenAICyberPolicyEvent(c, message, http.StatusOK, usage)
			if !wroteDownstream && !clientDisconnected {
				if failure := s.encryptedFunctionOutputFailover(ctx, account, lease.HandshakeHeaders(), message); failure != nil {
					lease.MarkBroken()
					return resultWithUsage(), failure
				}
			}
		}
		// 仅自包含加速 POST 的明确额度拒绝可沿原预算换号；无输出本身不能证明可重放。
		if accelerateHTTPSSE && reqStream && (eventType == "error" || eventType == "response.failed") &&
			isOpenAIExplicitStreamQuota(message) {
			lease.MarkBroken()
			quotaBody := openAICapacityShedRuleBody(message)
			errCode, errType, errMessage := parseOpenAIWSErrorEventFields(quotaBody)
			s.persistOpenAIWSRateLimitSignal(openAIWSForwardStreamPhaseContext(ctx, wsOutputStarted, message), account,
				lease.HandshakeHeaders(), quotaBody, errCode, errType, errMessage, mappedModel)
			upstreamTerminalEvent = "response.failed"
			if !clientDisconnected && ctx.Err() == nil && !wroteDownstream &&
				!c.Writer.Written() && !IsResponseCommitted(c) && turnState == "" && preferredConnID == "" &&
				ctx.Value(openAIWSHandshakeReplayKey{}) == true &&
				OpenAIWSAgentRecoveryCanRetry(ctx) && !OpenAIAgentRecoveryNoReplay(ctx) && codexWSAnchorFromContext(ctx) == nil &&
				openAIWSStreamQuotaReplayStatus(message) && openAIWSHandshakePayloadPortable(payloadAsJSONBytes(payload)) {
				partial := partialResultWithUsage()
				if partial != nil && partial.RequestID == "" {
					partial.RequestID = "ws_quota_" + uuid.NewString()
				}
				failure := s.newOpenAIWSRateLimitFailoverError(account, nil, quotaBody, "The usage limit has been reached")
				failure.Reason = OpenAIWSSSEQuotaRejectedReason
				return partial, failure
			}
			if !clientDisconnected && ctx.Err() == nil {
				id := responseID
				if id == "" {
					id = "resp_" + uuid.NewString()
				}
				source, _ := json.Marshal(gin.H{"sequence_number": nextSequenceNumber, "error": gin.H{
					"type": "rate_limit_error", "code": "usage_limit_reached", "message": "The usage limit has been reached",
				}})
				failed := buildOpenAIWSHTTPBridgeFailedEvent(id, originalModel, time.Now().Unix(), source, "")
				flushBufferedStreamEvents("quota_failure")
				MarkResponseCommitted(c)
				emitStreamMessage(failed, true)
				markOpenAIWSClientVisibleFailure(c, "response.failed", failed, &OpsUpstreamWSFailure{Phase: "upstream_event"})
			}
			var result *OpenAIForwardResult
			if openAIUsageHasTokens(usage) || imageCounter.Count() > 0 {
				result = resultWithUsage()
				result.ObservedUsageOnError = true
				result.ImageCount = imageCounter.Count()
				result.ImageOutputSizes = imageCounter.Sizes()
			}
			return result, errors.New("upstream response failed: usage_limit_reached")
		}
		if !wroteDownstream && !openAIUsageHasTokens(usage) && (eventType == "error" || eventType == "response.failed") {
			if retryFailure := configuredOpenAIStreamRetryFailure(ctx, message, extractOpenAISSEErrorMessage(message), usage); retryFailure != nil {
				lease.MarkBroken()
				return nil, retryFailure
			}
		}

		if eventType == "error" {
			if flushEarlyEvents && len(bufferedStreamEvents) > 0 {
				// Before metadata buffering this response was already committed.
				// Preserve that failure boundary instead of introducing a new
				// account failover for a request the provider already received.
				flushBufferedStreamEvents("error_event")
			}
			eventCtx := openAIWSForwardStreamPhaseContext(ctx, wsOutputStarted, message)
			modelUnavailable := s.handleOpenAIWSErrorEventTransientFailure(eventCtx, account, mappedModel, lease.HandshakeHeaders(), message)
			if modelUnavailable && !wroteDownstream && len(bufferedStreamEvents) == 0 && wsHeaders.Get(openAIWSTurnStateHeader) == "" && openAIWSModelFailureCanReplay(ctx, payloadAsJSONBytes(payload)) {
				lease.MarkBroken()
				return nil, s.newOpenAIWSModelFailoverError(account, message)
			}
			errCodeRaw, errTypeRaw, errMsgRaw := parseOpenAIWSErrorEventFields(message)
			s.persistOpenAIWSRateLimitSignal(eventCtx, account, lease.HandshakeHeaders(), message, errCodeRaw, errTypeRaw, errMsgRaw, mappedModel)
			errMsg := sanitizeUpstreamErrorMessage(strings.TrimSpace(errMsgRaw))
			if errMsg == "" {
				errMsg = "Upstream websocket error"
			}
			fallbackReason, canFallback := classifyOpenAIWSErrorEventFromRaw(errCodeRaw, errTypeRaw, errMsgRaw)
			if openAIEncryptedErrorCode(errCodeRaw) {
				errMsg = openAIEncryptedErrorRedacted
			}
			if fallbackReason == openAIWSFallbackReasonInvalidEncryptedContent {
				// 已向下游写出时返回的普通错误不携带 fallback reason，由 Forward 读取该标记补记 lineage。
				markOpenAIStreamInvalidEncryptedContent(c, message)
			}
			errCode, errType, errMessage := summarizeOpenAIWSErrorEventFieldsFromRaw(errCodeRaw, errTypeRaw, errMsgRaw)
			logOpenAIWSModeInfo(
				"error_event account_id=%d conn_id=%s idx=%d fallback_reason=%s can_fallback=%v err_code=%s err_type=%s err_message=%s",
				account.ID,
				connID,
				eventCount,
				truncateOpenAIWSLogValue(fallbackReason, openAIWSLogValueMaxLen),
				canFallback,
				errCode,
				errType,
				errMessage,
			)
			if fallbackReason == "previous_response_not_found" {
				logOpenAIWSModeInfo(
					"previous_response_not_found_diag account_id=%d account_type=%s conn_id=%s previous_response_id=%s previous_response_id_kind=%s response_id=%s event_idx=%d req_stream=%v store_disabled=%v conn_reused=%v session_hash=%s header_session_id=%s header_conversation_id=%s session_id_source=%s conversation_id_source=%s has_turn_state=%v turn_state_len=%d has_prompt_cache_key=%v err_code=%s err_type=%s err_message=%s",
					account.ID,
					account.Type,
					connID,
					truncateOpenAIWSLogValue(previousResponseID, openAIWSIDValueMaxLen),
					normalizeOpenAIWSLogValue(previousResponseIDKind),
					truncateOpenAIWSLogValue(responseID, openAIWSIDValueMaxLen),
					eventCount,
					reqStream,
					storeDisabled,
					lease.Reused(),
					truncateOpenAIWSLogValue(sessionHash, 12),
					openAIWSHeaderValueForLog(wsHeaders, "session_id"),
					openAIWSHeaderValueForLog(wsHeaders, "conversation_id"),
					normalizeOpenAIWSLogValue(sessionResolution.SessionSource),
					normalizeOpenAIWSLogValue(sessionResolution.ConversationSource),
					turnState != "",
					len(turnState),
					promptCacheKey != "",
					errCode,
					errType,
					errMessage,
				)
			}
			// error 事件后连接不再可复用，避免回池后污染下一请求。
			lease.MarkBroken()
			if !wroteDownstream && (errCodeRaw == "server_is_overloaded" || errCodeRaw == "slow_down") {
				failover := newOpenAIUpstreamFailoverError(http.StatusServiceUnavailable, lease.HandshakeHeaders(), message, errMsg, false)
				failover.RetryableOnSameAccount = false
				return nil, failover
			}
			if !wroteDownstream && canFallback {
				return nil, wrapOpenAIWSFallback(fallbackReason, errors.New(errMsg))
			}
			statusCode := openAIWSErrorHTTPStatusFromRaw(errCodeRaw, errTypeRaw)
			setOpsUpstreamError(c, statusCode, errMsg, "")
			contextRejected := IsUpstreamContextRejection(statusCode, message)
			if contextRejected {
				statusCode = http.StatusBadRequest
			}
			if reqStream && !clientDisconnected {
				flushBufferedStreamEvents("error_event")
				emitStreamMessage(message, true)
				if contextRejected {
					markOpenAIWSClientVisibleFailure(c, eventType, message)
				}
			}
			if !reqStream {
				fields := gin.H{"type": "upstream_error", "message": errMsg}
				if contextRejected {
					fields["type"], fields["code"] = "invalid_request_error", "context_length_exceeded"
				}
				c.JSON(statusCode, gin.H{"error": fields})
			}
			if openAIWSModelFailureStatus(account, message) != 0 {
				return nil, ErrOpenAIWSModelUnavailable
			}
			if IsUpstreamContextRejection(statusCode, message) {
				if openAIUsageHasTokens(usage) {
					result := resultWithUsage()
					result.ObservedUsageOnError, result.SLAExcluded = true, true
					return result, errGatewayContextRejection
				}
				return nil, errGatewayContextRejection
			}
			return nil, fmt.Errorf("openai ws error event: %s", errMsg)
		}

		if reqStream {
			// 仅暂存有界的控制元数据；created、工具、未知事件仍立即提交并禁止重放。
			if flushEarlyEvents && !wroteDownstream && isOpenAIWSSSEControlMetadata(eventType) &&
				len(bufferedStreamEvents) < openAIWSSSEMetadataMaxEvents &&
				len(message) <= openAIWSSSEMetadataMaxBytes-bufferedControlMetadataBytes {
				bufferedStreamEvents = append(bufferedStreamEvents, append([]byte(nil), message...))
				bufferedControlMetadataBytes += len(message)
				bufferedEventCount++
				continue
			}
			// 默认缓冲首 token 前的事件，保留既有的早期错误处理窗口。
			// 显式开启 HTTP SSE 加速时立即刷出，之后不再重放请求。
			shouldBuffer := !flushEarlyEvents && firstTokenMs == nil && !isTokenEvent && !isTerminalEvent
			if shouldBuffer {
				buffered := make([]byte, len(message))
				copy(buffered, message)
				bufferedStreamEvents = append(bufferedStreamEvents, buffered)
				bufferedEventCount++
				if debugEnabled && shouldLogOpenAIWSBufferedEvent(bufferedEventCount) {
					logOpenAIWSModeDebug(
						"buffer_enqueue account_id=%d conn_id=%s idx=%d event_idx=%d event_type=%s buffer_size=%d",
						account.ID,
						connID,
						bufferedEventCount,
						eventCount,
						truncateOpenAIWSLogValue(eventType, openAIWSLogValueMaxLen),
						len(bufferedStreamEvents),
					)
				}
			} else {
				flushBufferedStreamEvents(eventType)
				emitStreamMessage(message, isTerminalEvent || flushEarlyEvents)
			}
		} else {
			if responseField.Exists() && responseField.Type == gjson.JSON {
				finalResponse = []byte(responseField.Raw)
			}
		}

		if isTerminalEvent {
			if !clientDisconnected {
				markOpenAIWSClientVisibleFailure(c, eventType, message)
			}
			upstreamTerminalEvent = s.handleOpenAIWSTerminalTransientFailure(openAIWSForwardStreamPhaseContext(ctx, wsOutputStarted, message), account, mappedModel, lease.HandshakeHeaders(), message)
			if openAIWSModelFailureStatus(account, message) != 0 {
				lease.MarkBroken()
				flushStreamWriter(true)
				if !reqStream {
					c.Data(openAIWSModelFailureStatus(account, message), "application/json", message)
				}
				result := resultWithUsage()
				result.ObservedUsageOnError = true
				return result, ErrOpenAIWSModelUnavailable
			}
			if IsUpstreamContextRejection(openAIStreamFailureStatus(message, extractOpenAISSEErrorMessage(message)), message) {
				result := resultWithUsage()
				result.ObservedUsageOnError = true
				result.SLAExcluded = true
				return result, errGatewayContextRejection
			}
			// A terminal event must be the final JSON document in its WS message.
			// Ignore any tail for the completed client turn, but never reuse the
			// ambiguous upstream connection for another request.
			cleanExit = len(pendingJSONDocuments) == 0
			break
		}
	}

	if clientDisconnected && terminalEventCount == 0 {
		return resultWithUsage(), fmt.Errorf("openai ws stream incomplete after client disconnect: %w", context.Canceled)
	}
	if !reqStream {
		if clientDisconnected {
			return resultWithUsage(), nil
		}
		if len(finalResponse) == 0 {
			logOpenAIWSModeInfo(
				"missing_final_response account_id=%d conn_id=%s events=%d token_events=%d terminal_events=%d wrote_downstream=%v",
				account.ID,
				connID,
				eventCount,
				tokenEventCount,
				terminalEventCount,
				wroteDownstream,
			)
			if !wroteDownstream {
				return nil, wrapOpenAIWSFallback("missing_final_response", errors.New("no terminal response payload"))
			}
			return nil, errors.New("ws finished without final response")
		}

		if needModelReplace {
			finalResponse = s.replaceModelInResponseBody(finalResponse, mappedModel, originalModel)
		}
		finalResponse = s.correctToolCallsInResponseBody(finalResponse)
		populateOpenAIUsageFromResponseJSON(finalResponse, usage)
		if responseID == "" {
			responseID = strings.TrimSpace(gjson.GetBytes(finalResponse, "id").String())
		}

		if err := deliverOpenAINonStreamingBody(c, http.StatusOK, "application/json", stripOpenAISafetyReviewDetailsFromFailedResponseForClient(finalResponse)); err != nil {
			markClientDisconnected("downstream_write_error")
			return resultWithUsage(), &openAINonStreamingDeliveryError{err: err}
		}
	} else {
		flushStreamWriter(true)
	}

	if responseID != "" && stateStore != nil {
		ttl := s.openAIWSResponseStickyTTL()
		logOpenAIWSBindResponseAccountWarn(groupID, account.ID, responseID, stateStore.BindResponseAccount(ctx, groupID, responseID, account.ID, ttl))
		stateStore.BindResponseConn(responseID, lease.ConnID(), ttl)
	}
	agentFinish(!clientDisconnected && c.Request.Context().Err() == nil && (upstreamTerminalEvent == "response.completed" || upstreamTerminalEvent == "response.done"))
	if stateStore != nil && storeDisabled && sessionHash != "" {
		stateStore.BindSessionConn(groupID, sessionHash, lease.ConnID(), s.openAIWSSessionStickyTTL())
	}
	firstTokenMsValue := -1
	if firstTokenMs != nil {
		firstTokenMsValue = *firstTokenMs
	}
	logOpenAIWSModeDebug(
		"completed account_id=%d conn_id=%s response_id=%s stream=%v duration_ms=%d events=%d token_events=%d terminal_events=%d buffered_events=%d buffered_flushed=%d first_event=%s last_event=%s first_token_ms=%d wrote_downstream=%v client_disconnected=%v",
		account.ID,
		connID,
		truncateOpenAIWSLogValue(strings.TrimSpace(responseID), openAIWSIDValueMaxLen),
		reqStream,
		time.Since(startTime).Milliseconds(),
		eventCount,
		tokenEventCount,
		terminalEventCount,
		bufferedEventCount,
		flushedBufferedEventCount,
		truncateOpenAIWSLogValue(firstEventType, openAIWSLogValueMaxLen),
		truncateOpenAIWSLogValue(lastEventType, openAIWSLogValueMaxLen),
		firstTokenMsValue,
		wroteDownstream,
		clientDisconnected,
	)

	if anchor != nil {
		anchor.qualified = responseModelObserver.astraCompleted && !responseModelObserver.Conflict()
	}
	result := resultWithUsage()
	result.ImageCount = imageCounter.Count()
	result.ImageOutputSizes = imageCounter.Sizes()
	return result, nil
}

// ProxyResponsesWebSocketFromClient 处理客户端入站 WebSocket（OpenAI Responses WS Mode）并转发到上游。
// 当前实现按“单请求 -> 终止事件 -> 下一请求”的顺序代理，适配 Codex CLI 的 turn 模式。
// stripCodexSparkImageGenerationToolFromRawPayload removes the image_generation
// tool from a raw /responses payload when the upstream model is gpt-5.3-codex-spark.
// Spark rejects that tool upstream with HTTP 400 (invalid_request_error, param=tools);
// Codex clients advertise it by default. Returns the (possibly unchanged) payload,
// whether it changed, and any JSON decode error.
func stripCodexSparkImageGenerationToolFromRawPayload(payload []byte, model string) ([]byte, bool, error) {
	if !isCodexSparkModel(model) {
		return payload, false, nil
	}
	return stripOpenAIImageGenerationToolsFromRawPayload(payload)
}
