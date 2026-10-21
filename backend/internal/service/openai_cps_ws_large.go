package service

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	openaiwsv2 "github.com/Wei-Shaw/sub2api/internal/service/openai_ws_v2"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

func (s *OpenAIGatewayService) openOpenAICPSIngressTransport(ctx context.Context, c *gin.Context, a *Account, token string, first []byte) (openaiwsv2.FrameConn, http.Header, *openAICodexTicketWSReceipt, *codexWSAnchorTurn, func(), error) {
	if len(first) >= openAICPSLargeWSBody {
		binding, bindingErr := s.openAICPSContinuationFor(c, a, first)
		if bindingErr != nil || binding.scope == "connection_local" || gjson.GetBytes(first, "generate").Raw == "false" && !gjson.GetBytes(first, "store").Bool() {
			return nil, nil, nil, nil, nil, NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "CPS large continuation requires complete context and a generating new chain", nil)
		}
	}
	return s.recoverOpenAICPSIngressTransport(ctx, c, a, token, first)
}

type openAICPSHTTPFrameResponse struct {
	response *http.Response
	reader   *bufio.Reader
}

// 大新链在发送前切 HTTP，继续向 WS 客户端逐帧交付；不缓存历史、不支持 HTTP 原连接续接。
type openAICPSHTTPFrameConn struct {
	ctx          context.Context
	cancel       context.CancelFunc
	service      *OpenAIGatewayService
	c            *gin.Context
	account      *Account
	token        string
	responses    chan *openAICPSHTTPFrameResponse
	current      *openAICPSHTTPFrameResponse
	mu           sync.Mutex
	body         io.ReadCloser
	headers      http.Header
	failureDrain *time.Timer
}

func (f *openAICPSHTTPFrameConn) OpenAICPSResponseHeaders() http.Header {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.headers.Clone()
}

func newOpenAICPSHTTPFrameConn(ctx context.Context, s *OpenAIGatewayService, c *gin.Context, a *Account, token string) *openAICPSHTTPFrameConn {
	ctx, cancel := context.WithCancel(ctx)
	return &openAICPSHTTPFrameConn{ctx: ctx, cancel: cancel, service: s, c: c, account: a, token: token, responses: make(chan *openAICPSHTTPFrameResponse, 1)}
}

func (f *openAICPSHTTPFrameConn) WriteFrame(ctx context.Context, _ coderws.MessageType, payload []byte) error {
	if gjson.GetBytes(payload, "type").String() != "response.create" {
		return NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "CPS HTTP transport supports response.create; interrupt requires websocket transport", nil)
	}
	if gjson.GetBytes(payload, "generate").Raw == "false" && !gjson.GetBytes(payload, "store").Bool() {
		return NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "CPS explicit warmup requires websocket transport", nil)
	}
	if binding, err := f.service.openAICPSContinuationFor(f.c, f.account, payload); err != nil || binding.scope == "connection_local" {
		return NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "CPS HTTP continuation requires a persisted response or complete context", err)
	}
	body, err := sjson.DeleteBytes(payload, "type")
	if err != nil {
		return err
	}
	requestCtx := f.ctx
	deadline, hasDeadline := ctx.Deadline()
	if timeout := f.service.openAICPSFirstOutputTimeout(f.c, body); timeout > 0 {
		limit := time.Now().Add(timeout)
		if !hasDeadline || limit.Before(deadline) {
			deadline, hasDeadline = limit, true
		}
	}
	var headerGuard *openAIFirstOutputHeaderGuard
	if hasDeadline {
		requestCtx, headerGuard = newOpenAIFirstOutputHeaderGuard(requestCtx, func() {}, deadline)
	}
	transferred := false
	defer func() {
		if headerGuard != nil && !transferred {
			headerGuard.close()
		}
	}()
	request, err := f.service.buildOpenAICPSRequest(requestCtx, f.c, f.account, body, f.token)
	if err != nil {
		return err
	}
	if f.account.IsOpenAICPSCodexTicketEnabled() {
		if err = f.service.applyOpenAICodexTicketRequest(f.account, gjson.GetBytes(body, "model").String(), request); err != nil {
			return err
		}
	}
	response, err := f.service.sendOpenAICPS(request, f.account)
	if headerGuard != nil && headerGuard.stopHeaderWait() {
		if response != nil && response.Body != nil {
			response.Body.Close()
		}
		return errOpenAISSEFirstOutput
	}
	if err != nil {
		return err
	}
	if response == nil || response.Body == nil {
		return errors.New("CPS HTTP transport returned no response body")
	}
	if headerGuard != nil {
		response.Body = &openAIRequestContextReadCloser{ReadCloser: response.Body, cleanup: headerGuard.close}
		transferred = true
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		defer response.Body.Close()
		data := f.service.readUpstreamErrorBody(response)
		f.service.handleOpenAIAccountUpstreamError(ctx, f.account, response.StatusCode, response.Header, data, gjson.GetBytes(body, "model").String())
		return fmt.Errorf("CPS HTTP upstream rejected request: status=%d", response.StatusCode)
	}
	f.mu.Lock()
	f.body = response.Body
	f.headers = response.Header.Clone()
	f.mu.Unlock()
	if snapshot := ParseCodexRateLimitHeaders(response.Header); snapshot != nil {
		f.service.updateCodexUsageSnapshot(f.ctx, f.account.ID, snapshot)
	}
	select {
	case f.responses <- &openAICPSHTTPFrameResponse{response, bufio.NewReader(response.Body)}:
		return nil
	case <-f.ctx.Done():
		response.Body.Close()
		return f.ctx.Err()
	}
}

func (f *openAICPSHTTPFrameConn) ReadFrame(ctx context.Context) (coderws.MessageType, []byte, error) {
	if f.current == nil {
		select {
		case f.current = <-f.responses:
		case <-ctx.Done():
			return 0, nil, ctx.Err()
		case <-f.ctx.Done():
			return 0, nil, f.ctx.Err()
		}
	}
	currentBody := f.current.response.Body
	stop := context.AfterFunc(ctx, func() { currentBody.Close() })
	defer stop()
	limit := defaultMaxLineSize
	if f.service.cfg != nil && f.service.cfg.Gateway.MaxLineSize > 0 {
		limit = f.service.cfg.Gateway.MaxLineSize
	}
	var data []byte
	var eventType string
	for {
		line, err := readOpenAICPSHTTPFrameLine(f.current.reader, limit)
		if len(line) > limit || len(data)+len(line) > limit {
			return 0, nil, errors.New("CPS HTTP SSE event exceeds limit")
		}
		line = bytes.TrimRight(line, "\r\n")
		if bytes.HasPrefix(line, []byte("event:")) {
			eventType = string(bytes.TrimSpace(line[6:]))
		}
		if bytes.HasPrefix(line, []byte("data:")) {
			value := bytes.TrimPrefix(line, []byte("data:"))
			value = bytes.TrimPrefix(value, []byte(" "))
			if len(data) > 0 {
				data = append(data, '\n')
			}
			data = append(data, value...)
		}
		if len(line) == 0 && len(data) > 0 || err != nil && len(data) > 0 {
			if bytes.Equal(data, []byte("[DONE]")) {
				data = nil
				continue
			}
			if !gjson.ValidBytes(data) {
				return 0, nil, errors.New("CPS HTTP SSE contains invalid JSON")
			}
			if gjson.GetBytes(data, "type").String() == "" && eventType != "" {
				data, err = sjson.SetBytes(data, "type", eventType)
				if err != nil {
					return 0, nil, err
				}
			}
			if gjson.GetBytes(data, "type").String() == "error" {
				f.mu.Lock()
				if f.failureDrain == nil {
					body := f.current.response.Body
					f.failureDrain = time.AfterFunc(openAICPSFailureDrainTimeout, func() { body.Close() })
				}
				f.mu.Unlock()
			} else if openAIWSPassthroughIsTerminalOutput(data) {
				f.current.response.Body.Close()
				f.current = nil
				f.mu.Lock()
				if f.failureDrain != nil {
					f.failureDrain.Stop()
					f.failureDrain = nil
				}
				f.body = nil
				f.mu.Unlock()
			}
			return coderws.MessageText, data, nil
		}
		if err != nil {
			return 0, nil, err
		}
	}
}

func readOpenAICPSHTTPFrameLine(reader *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		chunk, err := reader.ReadSlice('\n')
		if len(line)+len(chunk) > limit {
			return nil, errors.New("CPS HTTP SSE line exceeds limit")
		}
		line = append(line, chunk...)
		if err != bufio.ErrBufferFull {
			return line, err
		}
	}
}

func (f *openAICPSHTTPFrameConn) Close() error {
	f.cancel()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failureDrain != nil {
		f.failureDrain.Stop()
		f.failureDrain = nil
	}
	if f.body != nil {
		return f.body.Close()
	}
	return nil
}
