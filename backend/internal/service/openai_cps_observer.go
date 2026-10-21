package service

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

type openAICPSResponseObserver struct {
	service          *OpenAIGatewayService
	c                *gin.Context
	account          *Account
	result           *OpenAIForwardResult
	start            time.Time
	limit            int
	line             []byte
	data             []byte
	event            string
	terminal         bool
	usageSeen        bool
	outputSeen       bool
	ttftMode         string
	finalJSON        []byte
	failure          *openAICPSStreamError
	failed           bool
	sticky           bool
	applied          bool
	model            string
	headers          http.Header
	images           *openAIImageOutputCounter
	state            *openAICPSResponseState
	transportHeaders http.Header
}

func (o *openAICPSResponseObserver) mergeTransportHeaders(headers http.Header) {
	changed := make(http.Header)
	for key, values := range headers {
		if !slices.Equal(values, o.transportHeaders[key]) {
			changed[key] = values
		}
	}
	o.transportHeaders = headers.Clone()
	o.state.Merge(changed)
	o.headers = o.state.Headers()
	o.result.UpstreamHeaders = o.headers.Clone()
}

func newOpenAICPSResponseObserver(s *OpenAIGatewayService, c *gin.Context, a *Account, result *OpenAIForwardResult, start time.Time, limit int) *openAICPSResponseObserver {
	model := firstNonEmpty(result.UpstreamModel, result.Model)
	return &openAICPSResponseObserver{service: s, c: c, account: a, result: result, start: start, limit: limit, images: newOpenAIImageOutputCounter(), ttftMode: s.openAITTFTMode(c.Request.Context()), model: model, headers: result.UpstreamHeaders.Clone(), state: s.newOpenAICPSResponseState(c.Request.Context(), a, result.UpstreamHeaders, model)}
}

// 保留终态证据但不实现 failover，避免已发送请求被外层重放。
type openAICPSStreamError struct {
	EventType  string
	Payload    []byte
	StatusCode int
	Model      string
	Headers    http.Header
	message    string
}

func (e *openAICPSStreamError) Error() string { return e.message }

// 不持有整个 transcript，只积累当前 SSE 帧并保留非流式交付所需的终态。
func (o *openAICPSResponseObserver) push(chunk []byte) error {
	for len(chunk) > 0 {
		end := bytes.IndexByte(chunk, '\n')
		if end < 0 {
			o.line = append(o.line, chunk...)
			break
		}
		o.line = append(o.line, chunk[:end]...)
		if len(o.line) > o.limit {
			return errors.New("CPS SSE line exceeds configured limit")
		}
		if err := o.processLine(bytes.TrimSuffix(o.line, []byte{'\r'})); err != nil {
			return err
		}
		o.line = o.line[:0]
		chunk = chunk[end+1:]
	}
	if len(o.line) > o.limit {
		return errors.New("CPS SSE line exceeds configured limit")
	}
	return nil
}

func (o *openAICPSResponseObserver) processLine(line []byte) error {
	switch {
	case len(line) == 0:
		o.observeEvent()
		o.data = o.data[:0]
		o.event = ""
	case bytes.HasPrefix(line, []byte("event:")):
		o.event = strings.TrimSpace(string(line[6:]))
	case bytes.HasPrefix(line, []byte("data:")):
		value := line[5:]
		if len(value) > 0 && value[0] == ' ' {
			value = value[1:]
		}
		if len(o.data) > 0 {
			o.data = append(o.data, '\n')
		}
		if len(o.data)+len(value) > o.limit {
			return errors.New("CPS SSE event exceeds configured limit")
		}
		o.data = append(o.data, value...)
	}
	return nil
}

func (o *openAICPSResponseObserver) finish() {
	if len(o.line) > 0 {
		_ = o.processLine(bytes.TrimSuffix(o.line, []byte{'\r'}))
	}
	o.observeEvent()
	o.line, o.data, o.event = nil, nil, ""
}

func (o *openAICPSResponseObserver) observeEvent() {
	if len(o.data) == 0 || bytes.Equal(o.data, []byte("[DONE]")) {
		return
	}
	event := effectiveOpenAISSEEventType(o.data, o.event)
	if o.state.Observe(o.data, event) {
		o.headers = o.state.Headers()
		o.result.UpstreamHeaders = o.headers.Clone()
	}
	if event == "" && gjson.GetBytes(o.data, "error").IsObject() {
		event = "error"
	}
	if _, ok := extractOpenAICPSUsageFromJSONBytes(o.data); ok {
		o.usageSeen = true
		o.service.parseSSEUsageBytesWithType(o.data, event, &o.result.Usage)
	}
	if id := gjson.GetBytes(o.data, "response.id").String(); id != "" {
		o.result.ResponseID = id
	}
	if o.model == "" {
		o.model = firstValidTrimmedGJSONString(o.data, "response.model", "model")
	}
	if observer := upstreamResponseModelObserverFromContext(o.c); observer != nil {
		observer.ObserveOpenAI(o.data, event)
	}
	o.images.AddSSEData(o.data)
	o.result.ImageCount, o.result.ImageOutputSizes = o.images.Count(), o.images.Sizes()
	o.outputSeen = o.outputSeen || openAIStreamDataStartsClientOutput(string(o.data), event)
	if o.result.FirstTokenMs == nil && openAIStreamDataStartsTTFT(string(o.data), event, false, o.ttftMode) {
		value := int(time.Since(o.start).Milliseconds())
		o.result.FirstTokenMs = &value
	}
	o.observeTerminal(event)
	if hit, code, message := detectOpenAICyberPolicy(o.data); hit {
		MarkOpsCyberPolicy(o.c, CyberPolicyMark{Code: code, Message: message, UpstreamStatus: 200, UpstreamInTok: o.result.Usage.InputTokens, UpstreamOutTok: o.result.Usage.OutputTokens})
	}
	if o.failed {
		o.applyFailureSideEffects()
	}
}

func (o *openAICPSResponseObserver) observeTerminal(event string) {
	if event == "error" {
		if !o.terminal || o.result.UpstreamTerminalEvent == "error" {
			o.setFailure(event)
		}
		return
	}
	if !openAIStreamEventTypeIsTerminal(event) || o.failed {
		return
	}
	if o.failure != nil && o.sticky && event != "response.failed" {
		return
	}
	o.terminal = true
	o.result.UpstreamTerminalEvent = event
	pending := o.failure
	o.failure = nil
	o.finalJSON = nil
	if response := gjson.GetBytes(o.data, "response"); response.IsObject() {
		o.finalJSON = append([]byte(nil), response.Raw...)
	}
	if event == "response.failed" || gjson.GetBytes(o.data, "response.status").String() == "failed" || gjson.GetBytes(o.data, "status").String() == "failed" {
		o.failed = true
		o.setFailure(event)
		if pending != nil && !gjson.GetBytes(o.data, "response.error").IsObject() && !gjson.GetBytes(o.data, "error").IsObject() {
			o.failure = pending
		}
	}
}

func (o *openAICPSResponseObserver) setFailure(event string) {
	message := extractOpenAISSEErrorMessage(o.data)
	if message == "" {
		message = "CPS upstream response failed"
	}
	o.terminal = true
	o.result.UpstreamTerminalEvent = event
	status := openAICPSFailureStatus(o.data, message)
	if status == http.StatusBadGateway {
		if transient := openAIWSPayloadTransientStatus(o.data); transient != 0 {
			status = transient
		}
	}
	o.failure = &openAICPSStreamError{EventType: event, Payload: append([]byte(nil), o.data...), StatusCode: status, Model: o.model, Headers: o.headers.Clone(), message: message}
	o.sticky = event == "error"
	if event == "error" || len(o.finalJSON) == 0 {
		o.finalJSON = append([]byte(nil), o.data...)
	}
}

// error 常被 response.failed 补充；保留失败事实，流结束后仅应用最终错误一次。
func (o *openAICPSResponseObserver) applyFailureSideEffects() {
	if o.failure == nil || o.applied {
		return
	}
	o.applied = true
	e := o.failure
	ctx := context.Background()
	if o.c != nil && o.c.Request != nil {
		ctx = context.WithoutCancel(o.c.Request.Context())
	}
	o.service.handleOpenAICPSFailureAccountSideEffects(ctx, o.account, e.Model, e.Headers, e.Payload)
	// 通用记录器还会再次观察质量失败；此处已完成一次账号副作用，只追加审计。
	setOpsUpstreamError(o.c, e.StatusCode, e.message, "")
	event := OpsUpstreamErrorEvent{Platform: PlatformOpenAI, UpstreamStatusCode: e.StatusCode, UpstreamRequestID: e.Headers.Get("x-request-id"), Passthrough: true, Kind: "stream_failed", Message: e.message}
	if o.account != nil {
		event.AccountID, event.AccountName = o.account.ID, o.account.Name
		event.ProxyID, event.ProxyName = opsUpstreamProxyID(o.account), opsUpstreamProxyName(o.account)
	}
	appendOpsUpstreamError(o.c, event)
}
