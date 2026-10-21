package service

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/requestcapture"
	openaiwsv2 "github.com/Wei-Shaw/sub2api/internal/service/openai_ws_v2"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

// CPS 只替换协议构造，实际出口继续由原 WS dialer、TLS 和代理租约决定。
func (s *OpenAIGatewayService) proxyResponsesWebSocketCPS(
	ctx context.Context, c *gin.Context, client *coderws.Conn, account *Account,
	token string, first []byte, hooks *OpenAIWSIngressHooks,
) (returnErr error) {
	ctx, cancel := context.WithCancel(withOpenAIPluginBypass(withOpenAICPSBypass(astraBorrowingForwardContext(ctx, account))))
	defer cancel()
	if !account.IsOpenAICPSCodexTicketEnabled() {
		ctx = WithAstraTicketBorrowingDisabled(ctx)
	}
	ctx = withCodexRequestStrategyConnectionScope(ctx, CodexRequestStrategyScopePassthrough)
	ctx, err := s.freezeOpenAICPSProfile(ctx, account)
	if err != nil {
		return err
	}
	first, err = openAICPSWSCreatePayload(first)
	if err != nil {
		return err
	}
	baseClient := &openAIWSClientFrameConn{conn: client, reader: openAIWSGetIngressReader(c, client),
		controlCtx: ctx, interTurnIdleTimeout: s.openAIWSIngressInterTurnIdleTimeout(), interTurnStarted: make(chan struct{}, 1)}
	controls := newOpenAICPSWSControlFrameConn(ctx, baseClient)
	defer controls.Stop()
	runtime := &openAICPSWSTurnRuntime{service: s, ctx: ctx, c: c, account: account, hooks: hooks,
		client: baseClient, lifecycle: newOpenAIWSPassthroughTurnLifecycle(true),
		meta: newOpenAIWSPassthroughUsageMeta(gjson.GetBytes(first, "model").String(), first)}
	runtime.images = newOpenAIImageOutputCounter()
	runtime.ttftMode = s.openAITTFTMode(ctx)
	startedAt := time.Now()
	if hooks != nil && !hooks.InitialTurnStartedAt.IsZero() {
		startedAt = hooks.InitialTurnStartedAt
	}
	runtime.turnStartedAt.Store(&startedAt)
	runtime.controls = controls
	runtime.token = token
	runtime.sessionKey = openAICPSSessionKey(c, account, c.Request.Header, first)
	runtime.connectionID = "cps_ws_" + uuid.NewString()
	defer s.expireOpenAICPSConnection(runtime.connectionID)
	runtime.active.Store(1)
	defer func() { runtime.finishUnsettled(returnErr) }()
	if err = runtime.checkRequest(1, first, runtime.meta.sessionRequestModel); err != nil {
		return err
	}
	if account.IsOpenAICPSCodexTicketEnabled() {
		runtime.hold = &codexTicketBusinessTurnHold{ctx: ctx, cancel: cancel, service: s, account: account}
		defer runtime.hold.close()
		if err = runtime.hold.begin(); err != nil {
			return err
		}
	}
	runtime.meta.initFromFirstFrame(first, runtime.meta.sessionRequestModel)
	runtime.meta.captureRequestedReasoningEffort(first)
	if err := ValidateOpenAICPSAccount(account); err != nil {
		return err
	}
	if !controls.StartTurn() {
		return NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "CPS websocket turn is already active", nil)
	}
	frames, handshake, receipt, anchor, release, err := s.openOpenAICPSIngressTransport(ctx, c, account, token, first)
	if release != nil {
		defer release()
	}
	if err != nil {
		return err
	}
	defer frames.Close()
	transportHeaderSource, _ := frames.(openAICPSResponseHeaderSource)
	if _, httpTransport := frames.(*openAICPSHTTPFrameConn); httpTransport {
		runtime.connectionID = ""
	} else {
		runtime.nativeWS = true
	}
	runtime.binding = s.bindOpenAIWSHandshake(account, runtime.meta.sessionRequestModel, nil)
	runtime.anchor = anchor
	runtime.headers = cloneHeader(handshake)
	state := s.newOpenAICPSResponseState(ctx, account, handshake, runtime.meta.sessionRequestModel)
	runtime.ctx = withOpenAICodexTicketWSReuse(ctx, receipt)
	if account.IsOpenAICPSCodexTicketEnabled() {
		frames = s.observeOpenAICodexTicketWSFrames(runtime.ctx, frames, receipt, account)
	}
	if anchor == nil {
		frames = &randomProxyObservedWSFrameConn{FrameConn: frames, account: account, source: s.accountRepo}
	}
	if capture := requestcapture.FromContext(ctx); capture != nil {
		frames = &captureUpstreamFrameConn{FrameConn: frames, capture: capture, account: account.ID}
	}
	observed := &openAICPSObservedFrameConn{FrameConn: frames, state: state, headerSource: transportHeaderSource}
	runtime.responseHeaderSource = observed
	frames = observed
	var restart func(context.Context, []byte, *openAICPSReplayProof) (openaiwsv2.FrameConn, error)
	if anchor == nil && !account.IsOpenAICPSCodexTicketEnabled() {
		restart = runtime.restartBeforeCommit
	}
	precommit := newOpenAICPSPrecommitFrames(runtime.ctx, frames, restart)
	precommit.allowAccountFailover = getAPIKeyFromContext(c) != nil
	if firstTimeout := runtime.outputDeadline(first).timeout; firstTimeout > 0 && firstTimeout < 2*openAICPSPrecommitGrace {
		precommit.grace = firstTimeout / 2
	}
	runtime.responseHeaderSource = precommit
	frames = precommit
	frames = &openAIWSPassthroughFirstOutputFrameConn{inner: frames, activeReadTimeout: s.openAIWSPassthroughIdleTimeout(),
		deadlineChanged: make(chan struct{}, 1), resolveDeadline: runtime.outputDeadline}
	clientFrames := &openAICPSWSClientFrameConn{openAIWSClientFrameConn: baseClient, runtime: runtime, controls: controls}
	// 首帧只投影经过账号隔离的请求头，不能重新引入已剥离的客户端 turn-state。
	firstHeaders, err := s.buildOpenAICPSHeaders(runtime.ctx, c, account, token, first)
	if err == nil {
		first, err = s.scopeOpenAICPSBody(c, account, first)
	}
	if err == nil {
		first, err = projectOpenAICPSWSMetadata(first, firstHeaders)
	}
	if err != nil {
		return err
	}
	if err = runtime.checkBinding(runtime.meta.sessionRequestModel, first); err != nil {
		return err
	}
	writeCtx, stopWrite := context.WithTimeout(runtime.ctx, s.openAIWSWriteTimeout())
	err = frames.WriteFrame(writeCtx, coderws.MessageText, first)
	stopWrite()
	if err != nil {
		if runtime.nativeWS && openAICPSPostSendTransportFailure(runtime.ctx, err) {
			s.cpsRuntime().recordSessionWSFailure(runtime.sessionKey)
		}
		return NewOpenAIWSClientCloseError(coderws.StatusGoingAway,
			"CPS websocket request write failed; reconnect with complete context", err)
	}
	_, exit := openaiwsv2.Relay(runtime.ctx, clientFrames, frames, first, runtime.relayOptions(handshake))
	if cause := context.Cause(ctx); cause != nil {
		if isOpenAIWSSessionPreempted(ctx) {
			return errOpenAIWSSessionPreempted
		}
		return baseClient.reader.closeForControl(ctx)
	}
	if exit == nil {
		return nil
	}
	var safeFailure *UpstreamFailoverError
	if errors.As(exit.Err, &safeFailure) {
		return safeFailure
	}
	if runtime.nativeWS && runtime.active.Load() != 0 && (exit.Stage == "read_upstream" || exit.Stage == "write_upstream") && openAICPSPostSendTransportFailure(runtime.ctx, exit.Err) {
		var closeErr *OpenAIWSClientCloseError
		if !errors.As(exit.Err, &closeErr) {
			s.cpsRuntime().recordSessionWSFailure(runtime.sessionKey)
		}
	}
	// response.create 已写出后不能凭未收到输出判断未执行；禁止账号重试和业务重放。
	var closeErr *OpenAIWSClientCloseError
	if errors.As(exit.Err, &closeErr) {
		return closeErr
	}
	return NewOpenAIWSClientCloseError(coderws.StatusGoingAway,
		"CPS websocket request ended before a terminal response; reconnect with complete context", exit.Err)
}

func (r *openAICPSWSTurnRuntime) relayOptions(headers http.Header) openaiwsv2.RelayOptions {
	options := openaiwsv2.RelayOptions{WriteTimeout: r.service.openAIWSWriteTimeout(), UpstreamDrainTimeout: openAIWSUsageDrainTimeout, FirstMessageSent: true}
	if r.hooks != nil {
		options.FirstTurnStartedAt = r.hooks.InitialTurnStartedAt
	}
	options.TakeNextTurnStartedAt = func() time.Time {
		if at := r.acceptedAt.Swap(nil); at != nil {
			return *at
		}
		return time.Time{}
	}
	options.OnTurnComplete = func(turn openaiwsv2.RelayTurnResult) {
		if r.pending.Load() || r.active.Swap(0) == 0 {
			return
		}
		turnNo := int(r.completed.Add(1))
		if r.hooks != nil && r.hooks.TurnStarted != nil && !turn.StartedAt.IsZero() {
			r.hooks.TurnStarted(turnNo, turn.StartedAt)
		}
		result := r.turnResult(turn, r.responseHeaders())
		if r.nativeWS && !r.terminalFailed && (turn.TerminalEventType == "response.completed" || turn.TerminalEventType == "response.done") {
			r.service.cpsRuntime().sessionWSSucceeded(r.sessionKey)
		}
		if store := r.service.getOpenAIWSStateStore(); store != nil && result.ResponseID != "" {
			_ = store.BindResponseAccount(r.ctx, getOpenAIGroupIDFromContext(r.c), result.ResponseID, r.account.ID, r.service.openAIWSResponseStickyTTL())
		}
		r.bindContinuation(result.ResponseID, turn.TerminalEventType)
		if r.hooks != nil && r.hooks.AfterTurn != nil {
			r.hooks.AfterTurn(turnNo, result, nil)
		}
		r.resetAccounting()
	}
	options.BeforeClientWrite = func(kind coderws.MessageType, payload []byte) {
		if kind == coderws.MessageText && openAIWSPassthroughIsTerminalOutput(payload) {
			r.lifecycle.beginTerminalWrite()
		}
	}
	options.AfterClientWrite = func(kind coderws.MessageType, payload []byte, writeErr error) {
		if kind != coderws.MessageText {
			return
		}
		if writeErr == nil {
			markOpenAIWSClientVisibleFailure(r.c, gjson.GetBytes(payload, "type").String(), payload)
			r.service.noteOpenAICodexTurnStateProvenance(r.c, r.account)
		}
		if openAIWSPassthroughIsTerminalOutput(payload) {
			if r.hold != nil {
				r.hold.finish()
			}
			r.lifecycle.finishTerminalWrite(writeErr == nil, r.client.markTurnCompleted)
			if writeErr == nil && r.controls != nil {
				r.controls.FinishTurn()
			}
		}
	}
	failureAccountSideEffectsApplied := false
	options.BeforeWriteClient = func(kind coderws.MessageType, payload []byte, _ bool) error {
		if kind == coderws.MessageText {
			event := gjson.GetBytes(payload, "type").String()
			if event == "response.created" && r.controls != nil {
				r.controls.ObserveResponse(payload)
			}
			if event == "response.created" {
				failureAccountSideEffectsApplied = false
			}
			if openAIWSPassthroughIsTerminalOutput(payload) {
				r.terminalFailed = event == "response.failed" || gjson.GetBytes(payload, "response.status").String() == "failed" || gjson.GetBytes(payload, "status").String() == "failed"
				r.confirmedInterrupt = event == "response.incomplete" &&
					gjson.GetBytes(payload, "response.incomplete_details.reason").String() == "interrupted"
			}
			r.observeAccounting(payload, event)
			if (event == "error" || event == "response.failed" || r.terminalFailed) && !failureAccountSideEffectsApplied {
				markOpenAIWSV2PassthroughCyberPolicy(r.c, payload)
				model, _ := r.meta.turnModels("")
				failureAccountSideEffectsApplied = r.service.handleOpenAICPSFailureAccountSideEffects(r.ctx, r.account, model, r.responseHeaders(), payload)
			}
		}
		return nil
	}
	return options
}

func (r *openAICPSWSTurnRuntime) turnResult(turn openaiwsv2.RelayTurnResult, headers http.Header) *OpenAIForwardResult {
	model, upstreamModel := r.meta.turnModels(turn.RequestModel)
	result := &OpenAIForwardResult{RequestID: turn.RequestID, ResponseID: turn.RequestID, Model: model, UsageUnavailable: !r.usageSeen,
		ImageCount: r.images.Count(), ImageOutputSizes: r.images.Sizes(), UpstreamHeaders: cloneHeader(headers), UpstreamEndpoint: openAIResponsesUpstreamEndpoint,
		UpstreamModel: openAIWSDifferentModel(model, upstreamModel), UpstreamResponseModel: turn.ResponseModel,
		UpstreamResponseModelConflict: turn.ResponseModelConflict, UpstreamResponseServiceTier: normalizeObservedOpenAIServiceTier(turn.ResponseServiceTier),
		Usage:       r.observedUsage,
		ServiceTier: r.meta.serviceTier.Load(), ReasoningEffort: r.meta.reasoningEffort.Load(), RequestedReasoningEffort: r.meta.requestedReasoningEffort.Load(),
		Stream: true, OpenAIWSMode: true, Duration: turn.Duration, FirstTokenMs: r.firstTokenMs,
		ResponseHeaders: cloneHeader(headers), UpstreamTerminalEvent: normalizeOpenAIWSTerminalEvent(turn.TerminalEventType)}
	if result.ImageCount > 0 {
		if request := r.request.Load(); request != nil {
			result.BillingModel, result.ImageSize, result.ImageInputSize = request.image.Model, request.image.SizeTier, request.image.InputSize
		}
	}
	return result
}

type openAICPSWSTurnRequest struct {
	body  []byte
	image OpenAIResponsesImageBillingConfig
}

type openAICPSWSTurnRuntime struct {
	service       *OpenAIGatewayService
	ctx           context.Context
	c             *gin.Context
	account       *Account
	hooks         *OpenAIWSIngressHooks
	client        *openAIWSClientFrameConn
	lifecycle     *openAIWSPassthroughTurnLifecycle
	meta          *openAIWSPassthroughUsageMeta
	binding       *openAIWSTurnBinding
	anchor        *codexWSAnchorTurn
	hold          *codexTicketBusinessTurnHold
	active        atomic.Int32
	completed     atomic.Int32
	pending       atomic.Bool
	acceptedAt    atomic.Pointer[time.Time]
	turnStartedAt atomic.Pointer[time.Time]
	ttftMode      string
	headers       http.Header
	// 仅由上游读取 goroutine 更新，终态结算回调在同一 goroutine 执行。
	usageSeen             bool
	images                *openAIImageOutputCounter
	observedUsage         OpenAIUsage
	responseID            string
	responseModel         string
	responseModelConflict bool
	firstTokenMs          *int
	controls              *openAICPSWSControlFrameConn
	request               atomic.Pointer[openAICPSWSTurnRequest]
	connectionID          string
	confirmedInterrupt    bool
	sessionKey            string
	nativeWS              bool
	terminalFailed        bool
	responseHeaderSource  openAICPSResponseHeaderSource
	token                 string
}

func (r *openAICPSWSTurnRuntime) finishUnsettled(err error) {
	if turn := r.active.Swap(0); turn != 0 && r.hooks != nil && r.hooks.AfterTurn != nil {
		if err == nil {
			err = errors.New("CPS websocket turn ended before terminal event")
		}
		var result *OpenAIForwardResult
		if r.images.Count() > 0 || r.usageSeen {
			result = r.turnResult(openaiwsv2.RelayTurnResult{RequestID: r.responseID, ResponseModel: r.responseModel,
				ResponseModelConflict: r.responseModelConflict}, r.headers)
			result.streamReadIncomplete = true
			if started := r.turnStartedAt.Load(); started != nil {
				result.Duration = time.Since(*started)
			}
		}
		r.hooks.AfterTurn(int(turn), result, err)
	}
}
