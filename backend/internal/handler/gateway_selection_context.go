package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/securityaudit"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type gatewaySelectionState struct {
	Key, SourceKey *service.APIKey
	Subscription   *service.UserSubscription
	Parsed         *service.ParsedRequest
	Mapping        service.ChannelMappingResult
	Model          string
	PublicModel    string
	Body           []byte
	Session        string
	Protocol       string
	StreamStarted  bool
	Release        func()
}

type gatewaySelectionFailure struct {
	status   int
	code     string
	message  string
	decision *securityaudit.Decision
}

func (e *gatewaySelectionFailure) Error() string { return e.message }

// 普通选号只更新局部调度上下文；真实换组才重新验证主体与目标组准入。
func (h *GatewayHandler) applyGatewaySelection(c *gin.Context, selection *service.AccountSelectionResult, state *gatewaySelectionState) bool {
	previous := c.Request.Context()
	state.PublicModel = state.Model
	if public, ok := service.RequestedPublicModelFromContext(previous); ok {
		state.PublicModel = public
	}
	if selection.SelectionCtx != nil {
		c.Request = c.Request.WithContext(selection.SelectionCtx)
	}
	group := selection.EffectiveGroup
	current, _ := middleware2.GetAPIKeyFromContext(c)
	if group == nil || (sameGatewaySelectionGroupID(state.Key.GroupID, &group.ID) &&
		(current == nil || sameGatewaySelectionGroupID(current.GroupID, &group.ID))) {
		return true
	}
	if selection.SelectionCtx == nil {
		c.Request = c.Request.WithContext(service.WithoutCompositeRouteContext(c.Request.Context()))
	}
	if err := h.prepareGatewaySelection(c, state, group); err != nil {
		if release := selectionReleaseFunc(selection); release != nil {
			release()
		}
		if selection.Account != nil {
			h.gatewayService.ReleaseAccountSession(context.Background(), selection.Account, state.Session)
		}
		h.writeGatewaySelectionFailure(c, state, err)
		return false
	}
	return true
}

func (h *GatewayHandler) prepareGatewaySelection(c *gin.Context, state *gatewaySelectionState, group *service.Group) error {
	key, err := h.gatewaySelectionKey(c, state.SourceKey, group)
	if err != nil {
		return err
	}
	group = key.Group
	model := state.PublicModel
	if err := gatewaySelectionModelsAllowed(c, key, state, model); err != nil {
		return err
	}
	subscription, err := h.gatewayService.ResolveSelectionSubscription(c.Request.Context(), key.UserID, group)
	if err != nil {
		if !errors.Is(err, service.ErrSubscriptionNotFound) {
			return &gatewaySelectionFailure{status: http.StatusServiceUnavailable, code: "api_error", message: "Fallback subscription unavailable"}
		}
		return &gatewaySelectionFailure{status: http.StatusForbidden, code: "permission_error", message: "No active subscription for fallback group"}
	}
	state.Key, state.Subscription = key, subscription
	ctx := context.WithValue(c.Request.Context(), ctxkey.Group, group)
	ctx = service.WithHeaderOverrideRequestScope(ctx, key.UserID, key.ID, key.GroupID)
	c.Request = c.Request.WithContext(ctx)
	c.Set(string(middleware2.ContextKeyAPIKey), key)
	c.Set(string(middleware2.ContextKeySubscription), subscription)
	if err := h.prepareGatewaySelectionBody(c, state, model); err != nil {
		return err
	}
	billingCtx := service.WithBillingUserRPMAdmission(c.Request.Context(), key.UserID)
	if err := h.billingCacheService.CheckBillingEligibility(billingCtx, key.User, key, group, subscription, service.QuotaPlatform(billingCtx, key)); err != nil {
		return err
	}
	if err := h.auditGatewaySelection(c, state); err != nil {
		return err
	}
	old := service.InflightReservationFromContext(c.Request.Context())
	c.Request = c.Request.WithContext(service.WithoutInflightReservation(c.Request.Context()))
	old.HandlerDone()
	state.Release, err = reserveInflightBalance(c, h.billingCacheService, h.gatewayService, key, subscription, tokenInflightEstimate(state.Model, state.Body))
	return err
}

func (h *GatewayHandler) prepareGatewaySelectionBody(c *gin.Context, state *gatewaySelectionState, model string) error {
	if upstream, ok := service.ResolvedUpstreamModelFromContext(c.Request.Context()); ok {
		model = upstream
	}
	state.Model = model
	state.Body = h.gatewayService.ReplaceModelInBody(state.Body, model)
	var err error
	if state.Protocol == service.ContentModerationProtocolAnthropicMessages {
		state.Body, _, err = applyAnthropicReasoningEffortPolicyForRequest(c, state.Key, state.Body)
	} else {
		state.Body, _, err = applyOpenAIReasoningEffortPolicyForRequest(c, state.Key, state.Body)
	}
	if err != nil {
		return &gatewaySelectionFailure{status: http.StatusForbidden, code: "permission_error", message: err.Error()}
	}
	if state.Parsed != nil {
		if err := state.Parsed.ReplaceBody(state.Body); err != nil {
			return &gatewaySelectionFailure{status: http.StatusBadRequest, code: "invalid_request_error", message: "Failed to prepare fallback request"}
		}
		state.Parsed.GroupID = state.Key.GroupID
	}
	state.Mapping, _ = h.gatewayService.ResolveChannelMappingAndRestrict(c.Request.Context(), state.Key.GroupID, model)
	if geminiImageGenerationRejected(c, state.Key, nil, model, state.Mapping.MappedModel) {
		return &gatewaySelectionFailure{status: http.StatusForbidden, code: "permission_error", message: service.ImageGenerationPermissionMessage()}
	}
	return nil
}

func (h *GatewayHandler) auditGatewaySelection(c *gin.Context, state *gatewaySelectionState) error {
	subject, _ := middleware2.GetAuthSubjectFromContext(c)
	// 入口已完成的原组审计不能代替目标组的安全策略。
	c.Set(securityAuditCompletedContextKey, false)
	decision := h.checkSecurityAudit(c, requestLogger(c, "handler.gateway.fallback"), state.Key, subject, state.Protocol, state.Model, state.Body)
	if decision != nil && !decision.AllowNextStage {
		return &gatewaySelectionFailure{message: "Fallback group security policy denied request", decision: decision}
	}
	return nil
}

func (h *GatewayHandler) writeGatewaySelectionFailure(c *gin.Context, state *gatewaySelectionState, err error) {
	var failure *gatewaySelectionFailure
	if errors.As(err, &failure) && failure.decision != nil {
		switch state.Protocol {
		case service.ContentModerationProtocolOpenAIChat:
			h.openAISecurityAuditError(c, failure.decision)
		case service.ContentModerationProtocolOpenAIResponses:
			h.responsesSecurityAuditError(c, failure.decision)
		default:
			h.anthropicSecurityAuditError(c, failure.decision)
		}
		return
	}
	status, code, message, retry := billingErrorDetails(err)
	if failure != nil {
		status, code, message = failure.status, failure.code, failure.message
	}
	if retry > 0 {
		c.Header("Retry-After", strconv.Itoa(retry))
	}
	if (state.Protocol == service.ContentModerationProtocolOpenAIChat || state.Protocol == service.ContentModerationProtocolOpenAIResponses) &&
		(state.StreamStarted || securityAuditStreamCommitted(c)) {
		writeGenericSecurityAuditSSEError(c, status, code, "", message)
		return
	}
	switch state.Protocol {
	case service.ContentModerationProtocolOpenAIChat:
		h.chatCompletionsErrorResponse(c, status, code, message)
	case service.ContentModerationProtocolOpenAIResponses:
		h.responsesErrorResponse(c, status, code, message)
	default:
		h.handleStreamingAwareError(c, status, code, message, state.StreamStarted)
	}
}
