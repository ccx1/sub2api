package handler

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *GatewayHandler) gatewaySelectionKey(c *gin.Context, source *service.APIKey, group *service.Group) (*service.APIKey, error) {
	if h.apiKeyService == nil || source == nil || source.User == nil {
		return nil, &gatewaySelectionFailure{status: http.StatusServiceUnavailable, code: "api_error", message: "Fallback authorization unavailable"}
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	latest, err := h.apiKeyService.GetByKeyUncached(ctx, source.Key)
	if err != nil && !errors.Is(err, service.ErrAPIKeyNotFound) {
		return nil, &gatewaySelectionFailure{status: http.StatusServiceUnavailable, code: "api_error", message: "Fallback authorization unavailable"}
	}
	if err != nil || latest == nil || latest.ID != source.ID || latest.UserID != source.UserID || latest.User == nil || latest.User.ID != source.User.ID {
		return nil, &gatewaySelectionFailure{status: http.StatusUnauthorized, code: "authentication_error", message: "Invalid API key"}
	}
	if latest.Status == service.StatusAPIKeyExpired || latest.IsExpired() {
		return nil, service.ErrAPIKeyExpired
	}
	if latest.Status == service.StatusAPIKeyQuotaExhausted || latest.IsQuotaExhausted() {
		return nil, service.ErrAPIKeyQuotaExhausted
	}
	if !latest.IsActive() || !latest.User.IsActive() {
		return nil, &gatewaySelectionFailure{status: http.StatusUnauthorized, code: "authentication_error", message: "API key is no longer eligible"}
	}
	if !sameGatewaySelectionGroupID(latest.GroupID, source.GroupID) || latest.ConcurrencyLimit != source.ConcurrencyLimit {
		return nil, &gatewaySelectionFailure{status: http.StatusServiceUnavailable, code: "api_error", message: "API key configuration changed; please retry"}
	}
	if !group.IsActive() || !service.ExclusiveOwnerGroupAllowed(group, latest.UserID) {
		return nil, &gatewaySelectionFailure{status: http.StatusForbidden, code: "permission_error", message: "Fallback group is unavailable"}
	}
	if latest.Group != nil && (!latest.Group.IsActive() ||
		!service.ExclusiveOwnerGroupAllowed(latest.Group, latest.UserID) ||
		(!latest.Group.IsSubscriptionType() && !latest.User.CanBindGroup(latest.Group.ID, latest.Group.IsExclusive))) {
		return nil, &gatewaySelectionFailure{status: http.StatusForbidden, code: "permission_error", message: "API key group authorization changed"}
	}
	if len(latest.IPWhitelist) > 0 || len(latest.IPBlacklist) > 0 {
		trustForwarded := h.cfg != nil && h.cfg.TrustForwardedIPForAPIKeyACL()
		allowed, _ := ip.CheckIPRestrictionWithCompiledRules(ip.GetSecurityClientIP(c, trustForwarded), latest.CompiledIPWhitelist, latest.CompiledIPBlacklist)
		if !allowed {
			return nil, &gatewaySelectionFailure{status: http.StatusForbidden, code: "permission_error", message: "Access denied"}
		}
	}
	denied, err := h.apiKeyService.GetUserGroupDeniedModels(ctx, latest.UserID)
	if err != nil {
		return nil, &gatewaySelectionFailure{status: http.StatusServiceUnavailable, code: "api_error", message: "Fallback model authorization unavailable"}
	}
	key := cloneAPIKeyWithGroup(latest, group)
	if err := h.apiKeyService.PrepareGroupUsagePolicy(ctx, key); err != nil {
		return nil, err
	}
	user := *latest.User
	user.UserGroupDeniedModels = append([]string(nil), denied[group.ID]...)
	key.User = &user
	return key, nil
}

func sameGatewaySelectionGroupID(left, right *int64) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func gatewaySelectionModelsAllowed(c *gin.Context, key *service.APIKey, state *gatewaySelectionState, public string) error {
	models := requestmodel.FromBodyCandidates(c.FullPath(), c.GetHeader("Content-Type"), state.Body)
	for index, model := range models {
		if model == state.Model {
			models[index] = public
		}
	}
	models = service.APIKeyModelCandidates(key, append(models, public))
	for _, model := range models {
		if key.Group.ModelAllowlistEnabled() && !key.Group.ModelAllowlist.Allows(model) {
			return &gatewaySelectionFailure{status: http.StatusNotFound, code: "not_found_error", message: "Model is not available for the fallback group"}
		}
	}
	if service.FirstUserGroupDeniedModel(key.User.UserGroupDeniedModels, models) != "" {
		return &gatewaySelectionFailure{status: http.StatusNotFound, code: "not_found_error", message: "Model is not available for your account in the fallback group"}
	}
	return nil
}
