package handler

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"strconv"
	"time"
)

func (h *OpenAIGatewayHandler) handleOpenAIAgentRecoveryError(c *gin.Context, err error, streaming bool) bool {
	var recovery *service.OpenAIAgentRecoveryError
	if !errors.As(err, &recovery) {
		return false
	}
	service.LogOpenAIAgentRecoveryRefusal(c.Request.Context(), recovery)
	committed := streaming || c.Writer.Written()
	if !committed && !recovery.RetryAt.IsZero() {
		seconds := max(int64(1), int64((time.Until(recovery.RetryAt)+time.Second-1)/time.Second))
		c.Header("Retry-After", strconv.FormatInt(seconds, 10))
	}
	h.handleStreamingAwareErrorWithCode(c, recovery.HTTPStatus(), recovery.ClientType(), recovery.ClientCode(), recovery.ClientMessage(), committed, false)
	return true
}

func (h *OpenAIGatewayHandler) handleOpenAIWSAgentRecoveryError(ctx context.Context, conn *coderws.Conn, err error, contexts ...*gin.Context) bool {
	var recovery *service.OpenAIAgentRecoveryError
	if !errors.As(err, &recovery) {
		return false
	}
	service.LogOpenAIAgentRecoveryRefusal(ctx, recovery)
	payload, _ := json.Marshal(map[string]any{
		"type": "error", "status": recovery.HTTPStatus(),
		"error": map[string]string{"type": recovery.ClientType(), "code": recovery.ClientCode(), "message": recovery.ClientMessage()},
	})
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_ = service.WriteCapturedWSClient(writeCtx, conn, coderws.MessageText, payload)
	status, reason := coderws.StatusPolicyViolation, recovery.ClientCode()
	if !recovery.RetryAt.IsZero() {
		status = coderws.StatusTryAgainLater
		reason += "; retry after " + recovery.RetryAt.UTC().Format(time.RFC3339)
	}
	closeOpenAIClientWS(conn, status, reason)
	return true
}
