package service

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

type vm2apiClaudeForwardInput struct {
	Body                                   []byte
	OriginalModel, UpstreamModel, Protocol string
	ClientStream                           bool
	StartTime                              time.Time
	Parsed                                 *ParsedRequest
	ClientTools                            apicompat.ResponsesClientToolMapping
}

func (s *GatewayService) forwardVM2APIClaudeNative(ctx context.Context, c *gin.Context, account *Account, parsed *ParsedRequest, start time.Time) (*ForwardResult, error) {
	model := claude.NormalizeModelID(parsed.Model)
	body := s.replaceModelInBody(parsed.Body.Bytes(), model)
	return s.forwardVM2APIClaude(ctx, c, account, vm2apiClaudeForwardInput{
		Body: body, OriginalModel: parsed.Model, UpstreamModel: model,
		Protocol: APIProtocolAnthropic, ClientStream: parsed.Stream, StartTime: start, Parsed: parsed,
	})
}

func (s *GatewayService) forwardVM2APIClaude(ctx context.Context, c *gin.Context, account *Account, input vm2apiClaudeForwardInput) (result *ForwardResult, forwardErr error) {
	headers := vm2apiClientHeaders(c).Clone()
	policy := s.evaluateBetaPolicy(ctx, headers.Get("Anthropic-Beta"), account, input.UpstreamModel)
	if policy.blockErr != nil {
		return nil, policy.blockErr
	}
	headers.Set("Anthropic-Beta", stripBetaTokensWithSet(headers.Get("Anthropic-Beta"), policy.filterSet))
	beginUpstreamResponseModelObservation(c)
	upstreamStream := gjson.GetBytes(input.Body, "stream").Bool()
	upstreamCtx, release := detachStreamUpstreamContext(ctx, upstreamStream)
	defer release()
	resp, err := s.vm2api.forwardInference(upstreamCtx, account, "/v1/messages", input.Body, headers)
	if err != nil {
		s.coolDownVM2APIUnreachable(ctx, account, err)
		return nil, s.handleUpstreamTransportError(ctx, c, account, err, OpsUpstreamErrorEvent{})
	}
	defer resp.Body.Close()
	usageReader := &vm2apiClaudeUsageReader{ReadCloser: resp.Body}
	resp.Body = usageReader
	defer func() {
		if result != nil && upstreamStream {
			cache5m, cache1h, seen5m, seen1h := usageReader.cacheDurations()
			if seen5m {
				result.Usage.CacheCreation5mTokens = cache5m
			}
			if seen1h {
				result.Usage.CacheCreation1hTokens = cache1h
			}
		}
	}()
	if resp.StatusCode >= 300 {
		return s.handleVM2APIClaudeError(ctx, c, account, resp, input)
	}
	if input.Parsed != nil && input.Parsed.OnUpstreamAccepted != nil {
		input.Parsed.OnUpstreamAccepted()
	}
	effort := NormalizeClaudeOutputEffort(gjson.GetBytes(input.Body, "output_config.effort").String())
	effort = ApplyThinkingEnabledFallback(effort, input.Body, input.UpstreamModel)
	if input.Protocol == APIProtocolResponses {
		if input.ClientStream {
			return s.handleResponsesStreamingResponse(resp, c, input.OriginalModel, input.UpstreamModel, effort, input.StartTime, input.ClientTools)
		}
		return s.handleResponsesBufferedStreamingResponse(resp, c, input.OriginalModel, input.UpstreamModel, effort, input.StartTime, input.ClientTools)
	}
	if input.Protocol == APIProtocolChatCompletions {
		if input.ClientStream {
			return s.handleCCStreamingFromAnthropic(resp, c, input.OriginalModel, input.UpstreamModel, effort, input.StartTime)
		}
		return s.handleCCBufferedFromAnthropic(resp, c, input.OriginalModel, input.UpstreamModel, effort, input.StartTime)
	}
	return s.handleVM2APIClaudeNative(ctx, c, account, resp, input)
}

func (s *GatewayService) handleVM2APIClaudeNative(ctx context.Context, c *gin.Context, account *Account, resp *http.Response, input vm2apiClaudeForwardInput) (*ForwardResult, error) {
	result := &ForwardResult{
		RequestID: resp.Header.Get("x-request-id"), UpstreamHeaders: resp.Header,
		Model: input.OriginalModel, UpstreamModel: input.UpstreamModel,
		Stream: input.ClientStream,
	}
	var err error
	if input.ClientStream {
		var streamResult *streamingResult
		streamResult, err = s.handleStreamingResponse(ctx, resp, c, account, input.StartTime, input.OriginalModel, input.UpstreamModel, false)
		if err != nil {
			return partialStreamUsageResult(c, resp, streamResult, input.OriginalModel, input.UpstreamModel, input.StartTime, err), err
		}
		if streamResult != nil {
			if streamResult.usage != nil {
				result.Usage = *streamResult.usage
			}
			result.FirstTokenMs, result.ClientDisconnect = streamResult.firstTokenMs, streamResult.clientDisconnect
		}
	} else {
		var usage *ClaudeUsage
		usage, err = s.handleNonStreamingResponse(ctx, resp, c, account, input.OriginalModel, input.UpstreamModel)
		if err != nil {
			return nil, err
		}
		if usage != nil {
			result.Usage = *usage
		}
	}
	result.UpstreamResponseModel = observedUpstreamResponseModel(c)
	result.UpstreamResponseModelConflict = observedUpstreamResponseModelConflict(c)
	result.UpstreamResponseServiceTier = observedUpstreamResponseServiceTier(c)
	result.Duration = time.Since(input.StartTime)
	return result, nil
}

func (s *GatewayService) handleVM2APIClaudeError(ctx context.Context, c *gin.Context, account *Account, resp *http.Response, input vm2apiClaudeForwardInput) (*ForwardResult, error) {
	body, _ := s.readUpstreamErrorBody(resp)
	message := sanitizeUpstreamErrorMessage(strings.TrimSpace(extractUpstreamErrorMessage(body)))
	setOpsUpstreamError(c, resp.StatusCode, message, "")
	if s.rateLimitService != nil {
		s.rateLimitService.HandleUpstreamError(ctx, account, resp.StatusCode, resp.Header, body, input.UpstreamModel)
	}
	if s.shouldFailoverUpstreamError(resp.StatusCode) {
		return nil, &UpstreamFailoverError{StatusCode: resp.StatusCode, ResponseBody: body}
	}
	switch input.Protocol {
	case APIProtocolResponses:
		writeResponsesError(c, mapUpstreamStatusCode(resp.StatusCode), "upstream_error", message)
	case APIProtocolChatCompletions:
		writeGatewayCCError(c, mapUpstreamStatusCode(resp.StatusCode), "upstream_error", message)
	default:
		c.JSON(mapUpstreamStatusCode(resp.StatusCode), gin.H{"type": "error", "error": gin.H{"type": "upstream_error", "message": message}})
	}
	return nil, fmt.Errorf("VM 上游请求失败: %d", resp.StatusCode)
}
