package service

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

var errOpenAIStreamIdleWithUsage = errors.New("stream data interval timeout")

func newOpenAIStreamIdleFailoverError() *UpstreamFailoverError {
	return &UpstreamFailoverError{
		StatusCode: http.StatusBadGateway, ResponseBody: openAITransportFailoverBody,
		Reason: "openai_stream_idle_timeout", SafeToFailoverAfterWrite: true,
		ConfiguredRetryUnsafe: true,
	}
}

func openAIStreamHasObservedWork(usage *OpenAIUsage, images, searches int) bool {
	if images > 0 || searches > 0 {
		return true
	}
	if usage == nil {
		return false
	}
	return usage.InputTokens > 0 || usage.OutputTokens > 0 || usage.ImageInputTokens > 0 ||
		usage.ImageOutputTokens > 0 || usage.CacheReadInputTokens > 0 || usage.ImageCacheReadTokens > 0 ||
		usage.CacheCreationInputTokens > 0 || usage.CacheCreation5mTokens > 0 || usage.CacheCreation1hTokens > 0 ||
		usage.CacheCreation30mInputTokens > 0 || usage.CacheCreation12hInputTokens > 0
}

// 已计量或已输出的流不得因沉默而重放，已发生用量交给原handler结算。
func openAIStreamIdlePartialResult(c *gin.Context, stream *openaiStreamingResult, headers http.Header,
	model, billingModel, upstreamModel string, tier, effort *string, started time.Time,
) *OpenAIForwardResult {
	if stream == nil || stream.usage == nil {
		return nil
	}
	result := &OpenAIForwardResult{
		RequestID: headers.Get("x-request-id"), ResponseID: stream.responseID, UpstreamHeaders: headers,
		Model: model, BillingModel: billingModel, UpstreamModel: upstreamModel, Usage: *stream.usage,
		ServiceTier: resolvedOpenAIUpstreamServiceTier(c, tier), ReasoningEffort: effort, Stream: true, Duration: time.Since(started),
		FirstTokenMs: stream.firstTokenMs, ClientDisconnect: stream.clientDisconnect,
		ImageCount: stream.imageCount, ImageOutputSizes: stream.imageOutputSizes, SearchCount: stream.searchCount,
	}
	applyObservedUpstreamResponseModel(c, result)
	stampOpenAIResponsesUpstreamEndpoint(c, result)
	return result
}
