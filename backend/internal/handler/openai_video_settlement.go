package handler

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

type videoLookupInput struct {
	endpoint              service.GrokMediaEndpoint
	taskID, upstreamID    string
	info                  service.GrokMediaRequestInfo
	account               *service.Account
	key                   *service.APIKey
	subject               middleware.AuthSubject
	subscription          *service.UserSubscription
	log                   *zap.Logger
	connectionFingerprint string
}

// 完成查询先确认稳定任务账单，下载随后才请求内容；不能把Redis在途claim当作已落款。
func (h *OpenAIGatewayHandler) forwardAndSettleVideoLookup(c *gin.Context, input videoLookupInput) {
	spool, err := newImageBillingResponse(c.Writer, false)
	if err != nil {
		h.errorResponse(c, 503, "api_error", "Video response unavailable")
		return
	}
	defer spool.close()
	original := c.Writer
	c.Writer = spool
	boundCtx := service.WithOpenAIVideoBinding(c.Request.Context(), input.connectionFingerprint)
	result, _, forwardErr := h.gatewayService.ForwardOpenAIVideo(boundCtx, c, input.account, service.OpenAIVideoEndpointStatus, input.taskID, input.upstreamID, nil, "", input.info)
	c.Writer = original
	if forwardErr != nil {
		if spool.status >= 400 {
			spool.passthrough()
		} else {
			h.errorResponse(c, 502, "upstream_error", "Video status unavailable")
		}
		return
	}
	if result != nil && result.VideoCount > 0 {
		billingCtx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 60*time.Second)
		bill := prepareGrokVideoCompletionBilling(billingCtx, h, input.log, input.key, input.subject, input.taskID, result)
		if bill == nil {
			cancel()
			h.errorResponse(c, 503, "video_settlement_unavailable", "Video settlement could not be confirmed; do not automatically retry creation")
			return
		}
		billingErr := h.recordVideoSettlement(billingCtx, c, input, bill)
		cancel()
		if billingErr != nil {
			input.log.Error("openai_video.settlement_failed", zap.Error(billingErr))
			h.errorResponse(c, 503, "video_settlement_unavailable", "Video settlement could not be confirmed; do not automatically retry creation")
			return
		}
	}
	if input.endpoint == service.OpenAIVideoEndpointContent {
		if result == nil || result.VideoCount <= 0 {
			h.errorResponse(c, http.StatusConflict, "video_not_ready", "Video is not ready")
			return
		}
		_, _, err = h.gatewayService.ForwardOpenAIVideo(boundCtx, c, input.account, service.OpenAIVideoEndpointContent, input.taskID, input.upstreamID, nil, "", input.info)
		if err != nil && !service.IsResponseCommitted(c) {
			h.errorResponse(c, 502, "upstream_error", "Video content unavailable")
		}
		return
	}
	if spool.failure != nil {
		h.errorResponse(c, 502, "upstream_error", "Video status could not be retained")
		return
	}
	spool.commitHeaders()
	_, _ = spool.file.Seek(0, io.SeekStart)
	_, _ = io.Copy(original, spool.file)
	original.Flush()
}

func (h *OpenAIGatewayHandler) recordVideoSettlement(ctx context.Context, c *gin.Context, input videoLookupInput, result *service.OpenAIForwardResult) error {
	return h.gatewayService.RecordUsage(ctx, &service.OpenAIRecordUsageInput{
		Result: result, APIKey: input.key, User: input.key.User, Account: input.account, Subscription: input.subscription,
		InboundEndpoint: GetInboundEndpoint(c), UpstreamEndpoint: "/v1/videos", UserAgent: c.GetHeader("User-Agent"), IPAddress: ip.GetClientIP(c),
		RequestPayloadHash: service.HashUsageRequestPayload([]byte(input.taskID)), APIKeyService: h.apiKeyService,
		QuotaPlatform: service.QuotaPlatform(c.Request.Context(), input.key), SessionID: service.ExtractClientSessionID(c),
		ChannelUsageFields: service.ChannelUsageFields{OriginalModel: input.info.Model, ChannelMappedModel: input.info.Model},
	})
}
