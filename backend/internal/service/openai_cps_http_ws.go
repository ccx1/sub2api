package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const openAICPSLargeWSBody = 15 * 1024 * 1024

func openAICPSPoolScope(c *gin.Context, a *Account, h http.Header, body ...[]byte) string {
	owner, _ := c.Get(openAIHTTPResponseOwnerContextKey)
	if identity, ok := owner.(openAIHTTPResponseOwner); ok {
		owner = identity.userID
	}
	var payload []byte
	if len(body) > 0 {
		payload = body[0]
	}
	return fmt.Sprintf("cps/%d/%d/%v/%x", getOpenAIGroupIDFromContext(c), a.ID, owner, sha256.Sum256([]byte(h.Get("User-Agent")+"/"+openAICPSSessionKey(c, a, h, payload))))
}

// 只有握手/租约阶段允许回退；WriteJSON 之后的错误始终作为不确定执行返回。
func (s *OpenAIGatewayService) prepareOpenAICPSHTTPWS(ctx context.Context, c *gin.Context, a *Account, body []byte, token string, binding openAICPSContinuation) (*http.Response, string, bool, error) {
	required := binding.scope == "connection_local" || gjson.GetBytes(body, "generate").Exists() && !gjson.GetBytes(body, "generate").Bool() && !gjson.GetBytes(body, "store").Bool()
	eligible := s.getOpenAIWSProtocolResolver().Resolve(a).Transport == OpenAIUpstreamTransportResponsesWebsocketV2
	if !eligible || len(body) >= openAICPSLargeWSBody {
		if required {
			return nil, "", false, fmt.Errorf("CPS request requires its original websocket; resend complete context")
		}
		return nil, "", false, nil
	}
	headers, receipt, err := s.buildOpenAICPSWSHeaders(ctx, c, a, token, body)
	if err != nil {
		return nil, "", false, err
	}
	proxy, anchor, release, err := s.pinOpenAICPSWSRoute(ctx, a, headers, receipt, gjson.GetBytes(body, "model").String())
	if err != nil {
		if release != nil {
			release()
		}
		return nil, "", false, err
	}
	defer func() {
		if release != nil {
			release()
		}
	}()
	if anchor != nil && anchor.cookie != "" {
		ctx = WithRegionalEgressBypass(ctx)
	}
	ctx = WithOpenAICPSCookieRepository(WithOpenAICPSCookieContext(ctx, a, receipt != nil || anchor != nil), s.accountRepo)
	if err = s.validateAstraSchedulingWSProxy(ctx, a, anchor); err != nil {
		return nil, "", false, err
	}
	if err = s.validateAstraWSHandshakeRoute(ctx, a.ID, anchor, AstraBorrowingRequiredFromContext(ctx)); err != nil {
		return nil, "", false, err
	}
	wsURL, err := s.buildOpenAIResponsesWSURL(a)
	if err != nil {
		return nil, "", false, err
	}
	scope := openAICPSPoolScope(c, a, headers, body)
	session := openAICPSSessionKey(c, a, headers, body)
	r := s.cpsRuntime()
	if !required && r.sessionUsesHTTP(session, time.Now()) {
		return nil, "", false, nil
	}
	pool := s.getOpenAIWSConnPool()
	model := strings.Clone(gjson.GetBytes(body, "model").String())
	groupID, enforceGroup := openAITurnAdmissionGroupFromContext(c)
	req := openAIWSAcquireRequest{Account: a, WSURL: wsURL, Headers: headers, ProxyURL: proxy, AnchorScope: scope,
		CPSWSRequired:      required,
		CPSResponseState:   func(h http.Header) *openAICPSResponseState { return s.newOpenAICPSResponseState(ctx, a, h, model) },
		CookieMode:         "preserve",
		CodexTicketReceipt: receipt, ForceNewConn: anchor != nil && binding.connection == "", PreferredConnID: binding.connection, ForcePreferredConn: required && binding.connection != "",
		BindHandshake: func(http.Header) *openAIWSTurnBinding {
			return s.bindOpenAIWSHandshake(a, model, nil)
		}, HeadersFactory: func(checkCtx context.Context, h http.Header) (http.Header, error) {
			_, admitErr := s.admitOpenAITurnWithGroup(checkCtx, a, model, groupID, enforceGroup)
			return h, admitErr
		}, CheckBinding: func(checkCtx context.Context, b *openAIWSTurnBinding) error {
			latest, admitErr := s.admitOpenAITurnWithGroup(checkCtx, a, model, groupID, enforceGroup)
			if admitErr != nil {
				return admitErr
			}
			return s.checkOpenAIWSBinding(latest, model, b)
		}}
	lease, missed, err := s.acquireOpenAICPSLeaseWithRecovery(ctx, pool, req, session, required, !required && anchor == nil)
	if missed {
		return nil, "", false, nil
	}
	if err != nil {
		var dialErr *openAIWSDialError
		if errors.As(err, &dialErr) && dialErr.StatusCode > 0 && s.rateLimitService != nil && ctx.Err() == nil {
			s.handleOpenAIAccountUpstreamError(ctx, a, dialErr.StatusCode, dialErr.ResponseHeaders, dialErr.ResponseBody, model)
		}
		if IsOpenAITurnAdmissionError(err) {
			return nil, "", false, err
		}
		if required {
			return nil, "", false, fmt.Errorf("CPS exact websocket unavailable; resend complete context: %w", err)
		}
		return nil, "", false, err
	}
	if err = receipt.validate(time.Now()); err != nil {
		lease.MarkBroken()
		lease.Release()
		return nil, "", false, err
	}
	latest, admitErr := s.admitOpenAITurn(ctx, c, a, gjson.GetBytes(body, "model").String())
	if admitErr == nil {
		admitErr = s.checkOpenAIWSBinding(latest, gjson.GetBytes(body, "model").String(), lease.conn.turnBinding)
	}
	if admitErr != nil {
		lease.MarkBroken()
		lease.Release()
		return nil, "", false, admitErr
	}
	wsBody, err := sjson.SetBytes(body, "stream", true)
	var payload []byte
	if err == nil {
		payload, err = openAICPSWSCreatePayload(wsBody)
	}
	if err == nil {
		projection := headers.Clone()
		if lite := extractOpenAICPSContext(c.Request.Header, body).Lite; validOpenAICPSProtocolHeader(lite) {
			projection.Set(openAICPSResponsesLiteHeader, lite)
		}
		payload, err = projectOpenAICPSWSMetadata(payload, projection)
	}
	writeAttempted := err == nil
	if writeAttempted {
		err = lease.WriteJSONWithContextTimeout(ctx, json.RawMessage(payload), s.openAIWSWriteTimeout())
	}
	if err != nil {
		lease.MarkBroken()
		lease.Release()
		if writeAttempted && openAICPSPostSendTransportFailure(ctx, err) {
			r.recordSessionWSFailure(session)
		}
		return nil, "", true, fmt.Errorf("CPS websocket execution uncertain; request was not replayed: %w", err)
	}
	// 来源出口租约必须保留到读取完终态；借用连接也不得进入普通空闲池。
	ownedRelease := release
	release = nil
	resp := s.openAICPSWSResponse(ctx, lease, session, anchor != nil, ownedRelease)
	connection := lease.ConnID()
	if anchor != nil {
		connection = ""
	}
	return resp, connection, true, nil
}

type openAICPSWSResponseBody struct {
	*io.PipeReader
	cancel context.CancelFunc
	state  *openAICPSResponseState
}

func (b *openAICPSWSResponseBody) OpenAICPSResponseHeaders() http.Header { return b.state.Headers() }

func (b *openAICPSWSResponseBody) Close() error { b.cancel(); return b.PipeReader.Close() }

func (s *OpenAIGatewayService) openAICPSWSResponse(ctx context.Context, lease *openAIWSConnLease, scope string, borrowed bool, release func()) *http.Response {
	ctx, cancel := context.WithCancel(ctx)
	reader, writer := io.Pipe()
	go func() {
		defer cancel()
		defer writer.Close()
		defer lease.Release()
		if release != nil {
			defer release()
		}
		if borrowed {
			defer lease.MarkBroken()
		}
		terminal := false
		transportFailure := false
		defer func() {
			if !terminal {
				lease.MarkBroken()
				s.expireOpenAICPSConnection(lease.ConnID())
				if transportFailure {
					s.cpsRuntime().recordSessionWSFailure(scope)
				}
			}
		}()
		for {
			payload, err := lease.ReadMessageWithContextTimeout(ctx, s.openAIWSPassthroughIdleTimeout())
			if err != nil {
				transportFailure = openAICPSPostSendTransportFailure(ctx, err)
				_ = writer.CloseWithError(err)
				return
			}
			if !gjson.ValidBytes(payload) {
				transportFailure = true
				_ = writer.CloseWithError(fmt.Errorf("invalid CPS upstream websocket JSON"))
				return
			}
			event := gjson.GetBytes(payload, "type").String()
			if lease.conn.cpsState != nil && lease.conn.cpsState.Observe(payload) {
				continue
			}
			terminal = openAIWSPassthroughIsTerminalOutput(payload) || event == "error"
			if _, err = writer.Write(append(append([]byte("data: "), payload...), '\n', '\n')); err != nil {
				terminal = false
				return
			}
			if terminal {
				if event == "error" {
					lease.MarkBroken()
				}
				if openAICPSSuccessfulTerminal(payload) {
					s.cpsRuntime().sessionWSSucceeded(scope)
				}
				_ = writer.Close()
				return
			}
		}
	}()
	h := lease.HandshakeHeaders()
	if lease.conn.cpsState != nil {
		h = lease.conn.cpsState.Headers()
	}
	if h == nil {
		h = make(http.Header)
	}
	h.Set("Content-Type", "text/event-stream")
	h.Del("Content-Length")
	h.Del("Content-Encoding")
	if lease.conn.cpsState != nil {
		lease.conn.cpsState.Merge(h)
	}
	return &http.Response{StatusCode: http.StatusOK, Header: h, Body: &openAICPSWSResponseBody{PipeReader: reader, cancel: cancel, state: lease.conn.cpsState}}
}
