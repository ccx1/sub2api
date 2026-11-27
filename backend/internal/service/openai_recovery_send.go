package service

import (
	"context"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
)

type openAIRecoverySendGinKey struct{}
type openAIRecoveryLogicalContextKey struct{}
type openAIWSBridgeSendKey struct{}
type openAIWSBridgeSendState struct {
	source []byte
	turn   int
	model  string
	sent   bool
}

// 所有本地报文/请求头策略完成之后检查实际HTTP报文；调用方负责交付确认。
func (s *OpenAIGatewayService) prepareOpenAIRecoveryAtSend(req *http.Request, account *Account) error {
	ctx := req.Context()
	if c, ok := ctx.Value(openAIRecoverySendGinKey{}).(*gin.Context); ok {
		if err := CheckUpstreamModeration(ctx, c, account); err != nil {
			return err
		}
		if err := checkAPIKeyLongContextRequestBeforeForward(ctx, c, req); err != nil {
			return err
		}
	}
	if recovery := openAIWSAgentRecoveryFromContext(ctx); recovery != nil {
		state, _ := ctx.Value(openAIWSBridgeSendKey{}).(*openAIWSBridgeSendState)
		if state == nil || req.GetBody == nil {
			return openAIAgentRecoveryError("body_unreadable")
		}
		reader, err := req.GetBody()
		if err != nil {
			return err
		}
		body, err := io.ReadAll(reader)
		_ = reader.Close()
		if err != nil {
			return err
		}
		if err := recovery.begin(account, state.source, body, req, "http_bridge"); err != nil {
			if !state.sent {
				return openAIWSUnsentAgentTurn(err, state.source, state.model, state.turn)
			}
			return openAIWSAgentRecoveryClose(err)
		}
		state.sent = true
		return nil
	}
	logical, ok := ctx.Value(openAIRecoveryLogicalContextKey{}).(context.Context)
	if !ok {
		logical = ctx
	}
	_, err := s.prepareOpenAIAgentRecoveryAttempt(logical, account, req)
	return err
}
