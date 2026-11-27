package service

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// 缓冲失败不能丢弃上游已报告的用量，也不能因此重放已发送请求。
func openAICompatBufferedPartialResult(c *gin.Context, resp *http.Response, usage OpenAIUsage,
	model, billingModel, upstreamModel string, started time.Time,
) *OpenAIForwardResult {
	usage.CacheReadKnown = false
	result := &OpenAIForwardResult{
		RequestID: resp.Header.Get("x-request-id"), UpstreamHeaders: resp.Header,
		Usage: usage, Model: model, BillingModel: billingModel, UpstreamModel: upstreamModel,
		Stream: false, Duration: time.Since(started),
	}
	applyObservedUpstreamResponseModel(c, result)
	stampOpenAIResponsesUpstreamEndpoint(c, result)
	return result
}
