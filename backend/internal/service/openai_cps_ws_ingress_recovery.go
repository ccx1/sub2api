package service

import (
	"context"
	"errors"
	"net/http"
	"time"

	openaiwsv2 "github.com/Wei-Shaw/sub2api/internal/service/openai_ws_v2"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func (s *OpenAIGatewayService) recoverOpenAICPSIngressTransport(ctx context.Context, c *gin.Context, a *Account, token string, first []byte) (openaiwsv2.FrameConn, http.Header, *openAICodexTicketWSReceipt, *codexWSAnchorTurn, func(), error) {
	binding, err := s.openAICPSContinuationFor(c, a, first)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	// 独立下游 socket 无法重用上一条 socket 的 connection-local 状态。
	if binding.scope == "connection_local" {
		return nil, nil, nil, nil, nil, NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "CPS continuation requires its original websocket; resend complete context", nil)
	}
	required := gjson.GetBytes(first, "generate").Raw == "false" && !gjson.GetBytes(first, "store").Bool()
	if len(first) < openAICPSLargeWSBody && gjson.GetBytes(first, "previous_response_id").String() == "" && !gjson.GetBytes(first, "store").Bool() {
		required = true
	}
	session := openAICPSSessionKey(c, a, c.Request.Header, first)
	if len(first) >= openAICPSLargeWSBody || !required && s.cpsRuntime().sessionUsesHTTP(session, time.Now()) {
		return s.openAICPSIngressHTTP(ctx, c, a, token, required)
	}
	wsURL, err := s.buildOpenAIResponsesWSURL(a)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	started := time.Now()
	for attempt := 0; ; attempt++ {
		releaseOpening, slotErr := s.cpsRuntime().acquireOpeningSlot(ctx, required)
		if slotErr != nil {
			if ctx.Err() != nil {
				return nil, nil, nil, nil, nil, ctx.Err()
			}
			return s.openAICPSIngressHTTP(ctx, c, a, token, required)
		}
		var permit *openAICPSOpeningPermit
		if !required {
			permit = s.cpsRuntime().acquireColdOpening(wsURL, time.Now())
			if permit == nil {
				releaseOpening()
				return s.openAICPSIngressHTTP(ctx, c, a, token, required)
			}
		}
		conn, h, receipt, anchor, release, dialErr := s.dialOpenAICPSIngressBudget(ctx, c, a, token, first, !required)
		releaseOpening()
		action := openAICPSOpeningRecovery(ctx, dialErr)
		permit.finish(time.Now(), dialErr == nil, dialErr != nil && action == openAICPSWSStop)
		if dialErr == nil {
			frames, ok := conn.(openaiwsv2.FrameConn)
			if ok {
				return frames, h, receipt, anchor, release, nil
			}
			conn.Close()
			dialErr = errors.New("CPS websocket upstream does not support frame relay")
		}
		if release != nil {
			release()
		}
		if action == openAICPSWSStop {
			return nil, h, receipt, anchor, nil, dialErr
		}
		exhausted := action == openAICPSWSRetry && s.cpsRuntime().recordSessionWSFailure(session)
		if action == openAICPSWSFallback || exhausted || attempt >= openAICPSWSMaxRetries {
			if !required && !errors.Is(dialErr, errOpenAICPSFastOpeningMiss) {
				s.cpsRuntime().pinSessionHTTP(session)
			}
			return s.openAICPSIngressHTTP(ctx, c, a, token, required)
		}
		if err = s.waitOpenAICPSWSRetry(ctx, attempt, started, dialErr); err != nil {
			if errors.Is(err, errOpenAICPSWSRetryBudget) {
				if !required {
					s.cpsRuntime().pinSessionHTTP(session)
				}
				return s.openAICPSIngressHTTP(ctx, c, a, token, required)
			}
			return nil, nil, nil, nil, nil, err
		}
	}
}

var errOpenAICPSFastOpeningMiss = errors.New("CPS native websocket opening missed the 800ms fast-path budget")

func (s *OpenAIGatewayService) dialOpenAICPSIngressBudget(ctx context.Context, c *gin.Context, a *Account, token string, first []byte, fast bool) (openAIWSClientConn, http.Header, *openAICodexTicketWSReceipt, *codexWSAnchorTurn, func(), error) {
	prepared, h, receipt, anchor, release, err := s.prepareOpenAICPSWSDial(ctx, c, a, token, first)
	if err != nil {
		return nil, h, receipt, anchor, release, err
	}
	if !fast {
		return s.completeOpenAICPSWSDial(prepared, a, h, receipt, anchor, release, gjson.GetBytes(first, "model").String())
	}
	dialCtx, cancel := context.WithTimeout(prepared, 800*time.Millisecond)
	defer cancel()
	conn, h, receipt, anchor, release, err := s.completeOpenAICPSWSDial(dialCtx, a, h, receipt, anchor, release, gjson.GetBytes(first, "model").String())
	if ctx.Err() == nil && errors.Is(dialCtx.Err(), context.DeadlineExceeded) {
		if conn != nil {
			conn.Close()
		}
		return nil, h, receipt, anchor, release, errOpenAICPSFastOpeningMiss
	}
	return conn, h, receipt, anchor, release, err
}

func (s *OpenAIGatewayService) openAICPSIngressHTTP(ctx context.Context, c *gin.Context, a *Account, token string, required bool) (openaiwsv2.FrameConn, http.Header, *openAICodexTicketWSReceipt, *codexWSAnchorTurn, func(), error) {
	if required {
		return nil, nil, nil, nil, nil, NewOpenAIWSClientCloseError(coderws.StatusGoingAway, "CPS request requires websocket transport; reconnect with complete context", nil)
	}
	return newOpenAICPSHTTPFrameConn(ctx, s, c, a, token), nil, nil, nil, nil, nil
}
