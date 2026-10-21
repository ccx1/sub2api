package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type vm2apiOpenAIForwardInput struct {
	Body                                                 []byte
	OriginalModel, BillingModel, UpstreamModel, Protocol string
	ClientStream                                         bool
	StartTime                                            time.Time
}

func (s *OpenAIGatewayService) forwardVM2APIResponses(ctx context.Context, c *gin.Context, account *Account, body []byte) (*OpenAIForwardResult, error) {
	if isOpenAIResponsesCompactPath(c) {
		writeResponsesError(c, http.StatusBadRequest, "unsupported_operation", "VM 托管账号暂不支持 compact")
		return nil, ErrVM2APIDirectExecution
	}
	original := gjson.GetBytes(body, "model").String()
	billing := resolveOpenAIForwardModel(account, original, "")
	upstream := normalizeOpenAIModelForUpstream(account, billing)
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	if payload == nil {
		return nil, fmt.Errorf("VM 请求必须是 JSON 对象")
	}
	payload["model"] = upstream
	wire, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return s.forwardVM2APIOpenAI(ctx, c, account, vm2apiOpenAIForwardInput{
		Body: wire, OriginalModel: original, BillingModel: billing, UpstreamModel: upstream,
		Protocol: APIProtocolResponses, ClientStream: gjson.GetBytes(body, "stream").Bool(), StartTime: time.Now(),
	})
}

func (s *OpenAIGatewayService) forwardVM2APIChat(ctx context.Context, c *gin.Context, account *Account, body []byte, cacheKey, defaultModel string) (*OpenAIForwardResult, error) {
	if !gjson.GetBytes(body, "messages").Exists() && gjson.GetBytes(body, "input").Exists() {
		var responses apicompat.ResponsesRequest
		if err := json.Unmarshal(body, &responses); err != nil {
			return nil, err
		}
		original, stream := responses.Model, responses.Stream
		billing := resolveOpenAIForwardModel(account, original, defaultModel)
		responses.Model, responses.Stream = normalizeOpenAIModelForUpstream(account, billing), true
		return s.forwardVM2APIConverted(ctx, c, account, &responses, vm2apiOpenAIForwardInput{
			OriginalModel: original, BillingModel: billing, UpstreamModel: responses.Model,
			Protocol: APIProtocolChatCompletions, ClientStream: stream, StartTime: time.Now(),
		})
	}
	var request apicompat.ChatCompletionsRequest
	if err := json.Unmarshal(body, &request); err != nil {
		return nil, err
	}
	original, stream := request.Model, request.Stream
	billing := resolveOpenAIForwardModel(account, original, defaultModel)
	upstream := normalizeOpenAIModelForUpstream(account, billing)
	request.Model = upstream
	responses, err := apicompat.ChatCompletionsToResponses(&request)
	if err != nil {
		return nil, err
	}
	responses.Stream = true
	if cacheKey != "" {
		responses.PromptCacheKey = cacheKey
	}
	return s.forwardVM2APIConverted(ctx, c, account, responses, vm2apiOpenAIForwardInput{
		OriginalModel: original, BillingModel: billing, UpstreamModel: upstream,
		Protocol: APIProtocolChatCompletions, ClientStream: stream, StartTime: time.Now(),
	})
}

func (s *OpenAIGatewayService) forwardVM2APIAnthropic(ctx context.Context, c *gin.Context, account *Account, body []byte, cacheKey, defaultModel string) (*OpenAIForwardResult, error) {
	var request apicompat.AnthropicRequest
	if err := json.Unmarshal(body, &request); err != nil {
		return nil, err
	}
	original, stream := request.Model, request.Stream
	applyOpenAICompatModelNormalization(&request)
	billing := resolveOpenAIForwardModel(account, request.Model, defaultModel)
	upstream := normalizeOpenAIModelForUpstream(account, billing)
	request.Model = upstream
	responses, err := apicompat.AnthropicToResponses(&request)
	if err != nil {
		return nil, err
	}
	responses.Stream = true
	if cacheKey != "" {
		responses.PromptCacheKey = cacheKey
	}
	return s.forwardVM2APIConverted(ctx, c, account, responses, vm2apiOpenAIForwardInput{
		OriginalModel: original, BillingModel: billing, UpstreamModel: upstream,
		Protocol: APIProtocolAnthropic, ClientStream: stream, StartTime: time.Now(),
	})
}

func (s *OpenAIGatewayService) forwardVM2APIConverted(ctx context.Context, c *gin.Context, account *Account, request *apicompat.ResponsesRequest, input vm2apiOpenAIForwardInput) (*OpenAIForwardResult, error) {
	normalizeResponsesRequestServiceTier(request)
	body, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	input.Body = body
	return s.forwardVM2APIOpenAI(ctx, c, account, input)
}

func (s *OpenAIGatewayService) forwardVM2APIOpenAI(ctx context.Context, c *gin.Context, account *Account, input vm2apiOpenAIForwardInput) (*OpenAIForwardResult, error) {
	if cacheKey := strings.TrimSpace(gjson.GetBytes(input.Body, "prompt_cache_key").String()); cacheKey != "" {
		var err error
		input.Body, err = sjson.SetBytes(input.Body, "prompt_cache_key", isolateOpenAIUpstreamSessionID(getAPIKeyIDFromContext(c), account, cacheKey))
		if err != nil {
			return nil, err
		}
	}
	if err := validateGPT61SolCompatRequest(input.Body, input.UpstreamModel); err != nil {
		writeResponsesError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return nil, err
	}
	// 业务准入仍由原入口执行；保留账号本身的客户端范围约束。
	restriction := s.detectCodexClientRestriction(c, account, input.Body)
	if restriction.Enabled && !restriction.Matched {
		c.JSON(http.StatusForbidden, gin.H{"error": gin.H{"type": "forbidden_error", "message": CodexClientRestrictionMessage(restriction)}})
		return nil, fmt.Errorf("codex client restriction denied")
	}
	stageMode1Request(c, account, input.Body)
	beginUpstreamResponseModelObservation(c)
	SetActualOpenAIUpstreamEndpoint(c, openAIResponsesUpstreamEndpoint)
	upstreamCtx, release := detachStreamUpstreamContext(ctx, gjson.GetBytes(input.Body, "stream").Bool())
	defer release()
	resp, err := s.vm2api.forwardInference(upstreamCtx, account, "/v1/responses", input.Body, vm2apiClientHeaders(c))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		s.coolDownVM2APIUnreachable(ctx, account, err)
		return nil, &UpstreamFailoverError{StatusCode: http.StatusBadGateway, ResponseBody: []byte(`{"error":{"type":"upstream_error","message":"VM 托管服务不可用"}}`)}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return s.handleVM2APIOpenAIError(ctx, c, account, resp, input)
	}
	result, err := s.handleVM2APIOpenAIResponse(ctx, c, account, resp, input)
	if result != nil {
		result.ServiceTier = resolvedOpenAIUpstreamServiceTier(c, extractOpenAIServiceTierFromBody(input.Body))
		result.ReasoningEffort = ExtractResponsesReasoningEffortFromBody(input.Body, input.UpstreamModel)
		result.UpstreamEndpoint = openAIResponsesUpstreamEndpoint
		s.bindHTTPResponseAccount(ctx, c, account, result.ResponseID)
	}
	return result, err
}

func (s *OpenAIGatewayService) handleVM2APIOpenAIResponse(ctx context.Context, c *gin.Context, account *Account, resp *http.Response, input vm2apiOpenAIForwardInput) (*OpenAIForwardResult, error) {
	if input.Protocol == APIProtocolAnthropic {
		if input.ClientStream {
			return s.handleAnthropicStreamingResponse(resp, c, account, input.OriginalModel, input.BillingModel, input.UpstreamModel, input.StartTime)
		}
		return s.handleAnthropicBufferedStreamingResponse(resp, c, account, input.OriginalModel, input.BillingModel, input.UpstreamModel, input.StartTime)
	}
	if input.Protocol == APIProtocolChatCompletions {
		if input.ClientStream {
			return s.handleChatStreamingResponse(resp, c, account, input.OriginalModel, input.BillingModel, input.UpstreamModel, input.StartTime, len(input.Body))
		}
		return s.handleChatBufferedStreamingResponse(resp, c, account, input.OriginalModel, input.BillingModel, input.UpstreamModel, input.StartTime)
	}
	result := &OpenAIForwardResult{
		RequestID: resp.Header.Get("x-request-id"), UpstreamHeaders: resp.Header,
		Model: input.OriginalModel, BillingModel: input.BillingModel, UpstreamModel: input.UpstreamModel, Stream: input.ClientStream,
	}
	var err error
	if input.ClientStream {
		var parsed *openaiStreamingResult
		parsed, err = s.handleStreamingResponse(ctx, resp, c, account, input.StartTime, input.OriginalModel, input.UpstreamModel)
		if parsed == nil {
			return nil, err
		}
		if parsed.usage != nil {
			result.Usage = *parsed.usage
		}
		result.FirstTokenMs, result.ResponseID = parsed.firstTokenMs, parsed.responseID
		result.ImageCount, result.ImageOutputSizes, result.SearchCount = parsed.imageCount, parsed.imageOutputSizes, parsed.searchCount
		result.ClientDisconnect = c.Request.Context().Err() != nil
	} else {
		var parsed *openaiNonStreamingResult
		parsed, err = s.handleNonStreamingResponse(ctx, resp, c, account, input.OriginalModel, input.UpstreamModel)
		if parsed == nil {
			return nil, err
		}
		if parsed.usage != nil {
			result.Usage = *parsed.usage
		}
		result.ResponseID = parsed.responseID
		result.ImageCount, result.ImageOutputSizes, result.SearchCount = parsed.imageCount, parsed.imageOutputSizes, parsed.searchCount
	}
	result.UpstreamResponseModel = observedUpstreamResponseModel(c)
	result.UpstreamResponseModelConflict = observedUpstreamResponseModelConflict(c)
	result.UpstreamResponseServiceTier = observedUpstreamResponseServiceTier(c)
	result.Duration = time.Since(input.StartTime)
	return result, err
}

func (s *OpenAIGatewayService) handleVM2APIOpenAIError(ctx context.Context, c *gin.Context, account *Account, resp *http.Response, input vm2apiOpenAIForwardInput) (*OpenAIForwardResult, error) {
	body := s.readUpstreamErrorBody(resp)
	message := sanitizeUpstreamErrorMessage(strings.TrimSpace(extractUpstreamErrorMessage(body)))
	setOpsUpstreamError(c, resp.StatusCode, message, "")
	if s.shouldFailoverOpenAIUpstreamResponse(account, resp.StatusCode, message, body) {
		disabled := s.handleFailoverSideEffects(ctx, resp, account, body, input.BillingModel)
		return nil, s.newOpenAIAccountFailoverError(account, resp.StatusCode, resp.Header, body, message, disabled, false)
	}
	if s.rateLimitService != nil {
		s.rateLimitService.HandleUpstreamError(ctx, account, resp.StatusCode, resp.Header, body, input.BillingModel)
	}
	switch input.Protocol {
	case APIProtocolAnthropic:
		writeAnthropicError(c, mapUpstreamStatusCode(resp.StatusCode), "upstream_error", message)
	case APIProtocolChatCompletions:
		writeChatCompletionsError(c, mapUpstreamStatusCode(resp.StatusCode), "upstream_error", message)
	default:
		writeResponsesError(c, mapUpstreamStatusCode(resp.StatusCode), "upstream_error", message)
	}
	return nil, fmt.Errorf("VM 上游请求失败: %d", resp.StatusCode)
}
