package service

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"net/http"
)

func deepSeekToolTextError(c *gin.Context, requestID string, err error) *apicompat.ResponsesError {
	const code = "upstream_tool_protocol_error"
	const message = "DeepSeek returned malformed text tool calls; no text tool call was executed. Retry with a fresh turn."
	setOpsUpstreamError(c, http.StatusOK, code, message)
	logger.L().Warn("openai.responses_tool_protocol_error", zap.String("request_id", requestID), zap.Error(err))
	return &apicompat.ResponsesError{Code: code, Message: message}
}
