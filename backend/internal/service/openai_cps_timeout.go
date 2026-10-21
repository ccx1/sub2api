package service

import (
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func (s *OpenAIGatewayService) openAICPSFirstOutputTimeout(c *gin.Context, body []byte) time.Duration {
	// /compact 是独立的非流式协议，继续使用其原有传输超时。
	if suffix := openAICPSOriginalRequestPathSuffix(c); suffix == "/compact" || strings.HasPrefix(suffix, "/compact/") {
		return 0
	}
	effort := CanonicalRequestedReasoningEffort(body, gjson.GetBytes(body, "model").String())
	if effort != nil {
		return s.openAIFirstOutputTimeout(*effort)
	}
	return s.openAIFirstOutputTimeout("")
}
