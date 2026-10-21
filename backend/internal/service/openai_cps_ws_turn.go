package service

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	openaiwsv2 "github.com/Wei-Shaw/sub2api/internal/service/openai_ws_v2"
	coderws "github.com/coder/websocket"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type openAICPSWSClientFrameConn struct {
	*openAIWSClientFrameConn
	runtime  *openAICPSWSTurnRuntime
	controls *openAICPSWSControlFrameConn
}

func (c *openAICPSWSClientFrameConn) WriteFrame(ctx context.Context, kind coderws.MessageType, payload []byte) error {
	// 原 client frame wrapper 会修补图片状态，CPS 下行必须保留原帧。
	if err := WriteCapturedWSClient(ctx, c.conn, kind, payload); err != nil {
		return err
	}
	if kind == coderws.MessageText && gjson.GetBytes(payload, "type").String() == "error" {
		markOpenAIWSClientVisibleFailure(c.runtime.c, "error", payload)
		// 裸 error 没有可靠终态，关闭连接使 relay 结算本轮并释放队列，不在不确定状态继续发下一轮。
		return NewOpenAIWSClientCloseError(coderws.StatusGoingAway, "CPS upstream returned an error; reconnect with complete context", nil)
	}
	return nil
}

func (c *openAICPSWSClientFrameConn) ReadFrame(ctx context.Context) (coderws.MessageType, []byte, error) {
	reader := openaiwsv2.FrameConn(c.openAIWSClientFrameConn)
	if c.controls != nil {
		reader = c.controls
	}
	kind, payload, err := reader.ReadFrame(ctx)
	if err != nil || kind != coderws.MessageText && kind != coderws.MessageBinary {
		return kind, payload, err
	}
	if !gjson.ValidBytes(payload) || !gjson.ParseBytes(payload).IsObject() {
		return kind, nil, NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "invalid CPS websocket frame", nil)
	}
	if gjson.GetBytes(payload, "type").String() == "response.create" {
		payload, err = openAICPSWSCreatePayload(payload)
		if err != nil {
			return kind, nil, err
		}
	}
	if err = c.runtime.acceptFrame(payload); err != nil {
		return kind, nil, err
	}
	if gjson.GetBytes(payload, "type").String() == "response.create" {
		payload, err = c.runtime.service.scopeOpenAICPSBody(c.runtime.c, c.runtime.account, payload)
		if err == nil {
			payload, err = projectOpenAICPSWSMetadata(payload, nil)
		}
	}
	return kind, payload, err
}

func openAICPSWSCreatePayload(raw []byte) ([]byte, error) {
	if !gjson.ValidBytes(raw) || !gjson.ParseBytes(raw).IsObject() {
		return nil, NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "invalid CPS response.create payload", nil)
	}
	frameType := gjson.GetBytes(raw, "type")
	if !frameType.Exists() {
		var err error
		raw, err = sjson.SetBytes(raw, "type", "response.create")
		if err != nil {
			return nil, err
		}
		frameType = gjson.GetBytes(raw, "type")
	}
	if frameType.Type != gjson.String || frameType.String() != "response.create" {
		return nil, NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "first CPS frame must be response.create", nil)
	}
	if stream := gjson.GetBytes(raw, "stream"); stream.Raw != "" && stream.Type != gjson.True {
		return nil, NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "CPS websocket requests require stream=true", nil)
	}
	raw, err := normalizeOpenAICPSBody(raw)
	if err != nil {
		return nil, err
	}
	return sjson.SetBytes(raw, "stream", true)
}

func (r *openAICPSWSTurnRuntime) acceptFrame(payload []byte) error {
	event := gjson.GetBytes(payload, "type").String()
	model := r.meta.requestModelForFrame(payload)
	if event == "session.update" {
		if sessionModel := gjson.GetBytes(payload, "session.model").String(); sessionModel != "" {
			model = strings.TrimSpace(sessionModel)
		}
	}
	if event != "response.create" {
		if event == "session.update" || strings.HasPrefix(event, "conversation.item.") {
			if err := r.checkBinding(model, payload); err != nil {
				return err
			}
		}
		r.meta.updateSessionRequestModel(payload)
		return nil
	}
	if !r.lifecycle.beginResponseCreate(r.client.markTurnStarted) {
		return NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "overlapping CPS response.create is not supported", nil)
	}
	turn := int(r.completed.Load()) + 1
	r.active.Store(int32(turn))
	r.pending.Store(true)
	if err := r.checkRequest(turn, payload, model); err != nil {
		r.lifecycle.cancelResponseCreate()
		return err
	}
	if r.hold != nil {
		if err := r.hold.begin(); err != nil {
			r.lifecycle.cancelResponseCreate()
			return err
		}
	}
	r.meta.updateFromResponseCreate(payload, model, model)
	r.meta.captureRequestedReasoningEffort(payload, model)
	at := time.Now()
	r.acceptedAt.Store(&at)
	r.turnStartedAt.Store(&at)
	r.pending.Store(false)
	return nil
}

func (r *openAICPSWSTurnRuntime) checkRequest(turn int, payload []byte, model string) error {
	if model == "" {
		return NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "CPS request requires an effective model", nil)
	}
	if previous := gjson.GetBytes(payload, "previous_response_id").String(); previous != "" {
		binding, err := r.service.openAICPSContinuationFor(r.c, r.account, payload)
		if err != nil {
			return NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, err.Error(), err)
		}
		if binding.scope == "connection_local" && binding.connection != r.connectionID {
			return NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "CPS continuation requires its original websocket; resend complete context", nil)
		}
	}
	if r.hooks != nil {
		if r.hooks.BeforePayloadParse != nil {
			if err := r.hooks.BeforePayloadParse(turn, payload, model); err != nil {
				return err
			}
		}
		if r.hooks.BeforeRequest != nil {
			if err := r.hooks.BeforeRequest(turn, payload, model); err != nil {
				return err
			}
		}
		if r.hooks.MapRequestModel != nil {
			mapped, err := r.hooks.MapRequestModel(turn, model)
			if err != nil {
				return err
			}
			if mapped = strings.TrimSpace(mapped); mapped != "" && mapped != model {
				return NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "CPS raw mode requires the requested model to match channel routing", nil)
			}
		}
		if r.hooks.BeforeTurn != nil {
			if err := r.hooks.BeforeTurn(turn); err != nil {
				return err
			}
		}
	}
	if err := r.checkBinding(model, payload); err != nil {
		return err
	}
	if err := r.checkRawPolicies(payload, model); err != nil {
		return err
	}
	if err := checkAccountRequestIntegrity(r.c, r.account, payload, payload); err != nil {
		return err
	}
	image, err := resolveOpenAIResponsesImageBillingConfigDetailedFromBody(payload, model)
	if err != nil {
		return err
	}
	continuationBody := []byte(`{"store":false}`)
	if gjson.GetBytes(payload, "store").Bool() {
		continuationBody = []byte(`{"store":true}`)
	}
	r.request.Store(&openAICPSWSTurnRequest{body: continuationBody, image: image})
	return nil
}

func (r *openAICPSWSTurnRuntime) checkBinding(model string, payload []byte) error {
	latest, err := r.service.admitOpenAITurn(r.ctx, r.c, r.account, model)
	if err == nil && r.binding != nil {
		err = r.service.checkOpenAIWSBinding(latest, model, r.binding)
		if err == nil && r.astraModelBoundaryChanged(model) {
			err = denyOpenAITurn("cps_astra_route_requires_reconnect")
		}
	}
	if err == nil && (!latest.IsOpenAICPSModeEnabled() || latest.IsOpenAICPSCodexTicketEnabled() != r.account.IsOpenAICPSCodexTicketEnabled()) {
		err = denyOpenAITurn("cps_request_mode_changed")
	}
	if err == nil && (r.binding != nil || !AstraBorrowingRequiredFromContext(r.ctx)) {
		err = r.service.validateAstraSchedulingWSProxy(r.ctx, r.account, r.anchor)
	}
	if err == nil && r.anchor != nil {
		err = r.service.validateAstraWSHandshakeRoute(r.ctx, r.account.ID, r.anchor, AstraBorrowingRequiredFromContext(r.ctx))
	}
	if err != nil && r.c != nil && r.c.Request != nil {
		r.service.invalidateOpenAIWSTurnStateAfterAdmissionFailureForRequest(r.ctx, r.c, payload, r.account.ID, err)
	}
	return err
}

func (r *openAICPSWSTurnRuntime) checkRawPolicies(payload []byte, model string) error {
	updated, blocked, err := r.service.applyOpenAIFastPolicyToWSResponseCreate(r.ctx, r.account, model, payload)
	if err != nil {
		return err
	}
	if blocked != nil {
		MarkOpsClientBusinessLimited(r.c, OpsClientBusinessLimitedReasonLocalPolicyDenied)
		return NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, blocked.Message, blocked)
	}
	if !bytes.Equal(updated, payload) {
		return NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "CPS raw mode conflicts with the configured service tier policy", nil)
	}
	updated, err = applyOpenAIWSReasoningEffortPolicy(payload, r.hooks)
	if err != nil {
		return NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, err.Error(), err)
	}
	if !bytes.Equal(updated, payload) {
		return NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "CPS raw mode conflicts with the configured reasoning policy", nil)
	}
	return nil
}

func (r *openAICPSWSTurnRuntime) outputDeadline(payload []byte) openAIWSPassthroughFirstOutputDeadline {
	reasoning := ""
	if value := r.meta.reasoningEffort.Load(); value != nil {
		reasoning = *value
	}
	timeout := r.service.openAIFirstOutputTimeout(reasoning)
	if timeout <= 0 {
		timeout = r.service.openAIWSPassthroughIdleTimeout()
	}
	model := strings.TrimSpace(gjson.GetBytes(payload, "model").String())
	return openAIWSPassthroughFirstOutputDeadline{timeout: timeout, startedAt: time.Now(), requestModel: model, reasoningEffort: reasoning}
}

var errOpenAICPSWSBorrowedTicketConflict = errors.New("CPS websocket native ticket conflicts with the borrowed proxy cookie")

func (r *openAICPSWSTurnRuntime) astraModelBoundaryChanged(model string) bool {
	if !r.account.IsOpenAICPSCodexTicketEnabled() || r.binding == nil {
		return false
	}
	managed := r.anchor != nil && r.anchor.cookie != ""
	if r.service.cfg != nil {
		pool := r.service.cfg.AstraRouting(r.ctx).CookiePool
		managed = managed || pool.Enabled && slices.Contains(pool.TargetAccountIDs, r.account.ID)
	}
	return managed && (r.binding.model == "gpt-6-astra") != (model == "gpt-6-astra")
}

func (r *openAICPSWSTurnRuntime) resetAccounting() {
	r.usageSeen, r.observedUsage = false, OpenAIUsage{}
	r.images = newOpenAIImageOutputCounter()
	r.responseID, r.responseModel, r.responseModelConflict, r.firstTokenMs = "", "", false, nil
	r.confirmedInterrupt = false
	r.terminalFailed = false
}

func (r *openAICPSWSTurnRuntime) bindContinuation(id, terminal string) {
	request := r.request.Load()
	if request == nil || id == "" {
		return
	}
	connection := ""
	body := request.body
	if !r.terminalFailed && (terminal == "response.completed" || terminal == "response.done") ||
		r.confirmedInterrupt && r.controls != nil && r.controls.Interrupted() {
		if !gjson.GetBytes(body, "store").Bool() {
			connection = r.connectionID
		}
	} else {
		body, _ = sjson.SetBytes(body, "store", false)
	}
	r.service.bindOpenAICPSContinuation(r.ctx, r.c, r.account, body, id, connection)
}

func (r *openAICPSWSTurnRuntime) observeAccounting(payload []byte, event string) {
	if _, ok := extractOpenAICPSUsageFromJSONBytes(payload); ok {
		r.usageSeen = true
		r.service.parseSSEUsageBytesWithType(payload, event, &r.observedUsage)
	}
	r.images.AddSSEData(payload)
	if id := gjson.GetBytes(payload, "response.id").String(); id != "" {
		r.responseID = id
	} else if id := gjson.GetBytes(payload, "response_id").String(); id != "" {
		r.responseID = id
	}
	if model := gjson.GetBytes(payload, "response.model").String(); model != "" {
		r.responseModelConflict = r.responseModelConflict || r.responseModel != "" && r.responseModel != model
		r.responseModel = model
	}
	if r.firstTokenMs == nil && openAIStreamDataStartsTTFT(string(payload), event, false, r.ttftMode) {
		if start := r.turnStartedAt.Load(); start != nil {
			value := int(time.Since(*start).Milliseconds())
			r.firstTokenMs = &value
		}
	}
}
