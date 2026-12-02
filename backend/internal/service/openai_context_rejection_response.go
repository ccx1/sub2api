package service

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// 原生 Responses 保留本地结构化脱敏和字段白名单；只纠正被中转包装的5xx。
func (s *OpenAIGatewayService) writeOpenAIContextRejectionPreservingFields(c *gin.Context, account *Account, resp *http.Response, body []byte) {
	c.Set(OpsContextRejectionStatusKey, resp.StatusCode)
	message := extractOpenAISSEErrorMessage(body)
	setOpsUpstreamError(c, resp.StatusCode, "context_length_exceeded: "+sanitizeOpenAIPassthroughClientErrorText(account, message), "")
	MarkOpsRequestScopedError(c, "invalid_request_error")
	writeOpenAIPassthroughResponseHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)
	MarkResponseCommitted(c)
	writeOpenAIPassthroughStructuredErrorEnvelope(c, http.StatusBadRequest, resp.Header, body, account, "invalid_request_error", message, "Input exceeds the context window of this model")
}
