package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const modelListingGroupsKey = "api_key.model_listing_groups"

func GetModelListingGroups(c *gin.Context) ([]*service.APIKey, bool) {
	value, exists := c.Get(modelListingGroupsKey)
	groups, valid := value.([]*service.APIKey)
	return groups, exists && valid
}

// 排队后的目录复核与初始请求使用同一端点/平台条件。
func AllowsAPIKeyModelListingGroup(c *gin.Context, key *service.APIKey) bool {
	return key != nil && key.Group != nil && multiGroupEndpointAllows(c, key.Group, nil, false, false)
}

func isMultiGroupModelListing(c *gin.Context) bool {
	path := c.Request.URL.Path
	return c.Request.Method == http.MethodGet && (path == "/v1/models" || path == "/models") &&
		!c.Request.URL.Query().Has("model") && c.Query("client_version") == "" && c.Query("format") != "codex"
}

func selectAPIKeyRequestGroup(c *gin.Context, keys *service.APIKeyService, subscriptions *service.SubscriptionService, cfg *config.Config, key *service.APIKey, google bool) (*service.APIKey, error) {
	if groupID, _, ok := service.VideoTaskOwnerRoute(c.Request.Context(), key); ok && groupID != nil {
		pinned, err := keys.PinAPIKeyGroup(c.Request.Context(), key, *groupID)
		if err != nil {
			AbortWithError(c, http.StatusForbidden, "VIDEO_TASK_GROUP_UNAVAILABLE", "Video task group is unavailable")
			return nil, err
		}
		return pinned, nil
	}
	multi := len(key.ConfiguredGroupIDs()) > 1
	if !multi {
		return key, nil
	}
	path, route := c.Request.URL.Path, c.FullPath()
	if path == "/v1/sub2api/billing" || path == "/v1/usage" || isAuthoritativeKeyRead(c) || isAsyncImageTaskRead(c.Request.Method, path) {
		if path == "/v1/sub2api/billing" || path == gatewayGroupHealthPath {
			groups, err := keys.ModelListingGroups(c.Request.Context(), key, nil)
			if err != nil {
				return nil, err
			}
			return groups[0], nil
		}
		return keys.ApplyGroupPolicy(c.Request.Context(), key)
	}
	tools := service.IsDeepseekToolsRoute(route)
	models, body, err := multiGroupRequestModels(c, key, tools)
	if err != nil || c.IsAborted() {
		return nil, err
	}
	kind := "token"
	if tools {
		kind = service.DeepseekToolsGroupKind
	} else if strings.Contains(path, "/images/") {
		kind = "image"
	} else if strings.Contains(path, "/videos") {
		kind = "video"
	}
	checkBilling := cfg.RunMode != config.RunModeSimple && c.Request.Method != http.MethodGet && !strings.HasSuffix(path, "/count_tokens")
	balanceDenied := false
	accepts := func(candidate *service.APIKey) bool {
		if !multiGroupEndpointAllows(c, candidate.Group, body, google, tools) {
			return false
		}
		if checkBilling && !candidate.Group.IsSubscriptionType() && !service.IsExclusivePrivateRequest(candidate) &&
			apiKeyBalanceBelowAuthThreshold(candidate.User.Balance, cfg) {
			balanceDenied = true
			return false
		}
		return true
	}
	ctx := context.WithValue(c.Request.Context(), ctxkey.UserID, key.UserID)
	ctx = service.WithAPIKeyGroupRequest(ctx, path, body)
	ctx = service.WithAPIKeyRequestFiles(ctx, body)
	if google {
		name, err := service.GeminiCacheGroupRequestName(c.Param("cacheID"), body)
		if err != nil {
			return nil, err
		}
		if name != "" {
			selected, err := keys.SelectGeminiCacheGroup(ctx, key, name)
			if err != nil {
				return nil, err
			}
			if !accepts(selected) || !service.APIKeyGroupAllowsRequestModels(selected, models) {
				return nil, service.ErrGroupNotAllowed
			}
			c.Request = c.Request.WithContext(service.WithAPIKeyGroupConstraint(ctx, selected))
			return selected, nil
		}
		if c.Request.Method == http.MethodGet && strings.HasSuffix(path, "/cachedContents") {
			selected, err := keys.PinAPIKeyGroup(ctx, key, key.ConfiguredGroupIDs()[0])
			if err != nil {
				return nil, err
			}
			c.Request = c.Request.WithContext(service.WithAPIKeyGroupConstraint(ctx, selected))
			return selected, nil
		}
	}
	if previous := gjson.GetBytes(body, "previous_response_id").String(); previous != "" {
		selected, err := keys.SelectContinuationGroup(ctx, key, previous)
		if err != nil {
			return nil, err
		}
		if !accepts(selected) || !service.APIKeyGroupAllowsRequestModels(selected, models) {
			return nil, service.ErrGroupNotAllowed
		}
		c.Request = c.Request.WithContext(service.WithAPIKeyGroupConstraint(ctx, selected))
		return selected, nil
	}
	if tools && (route == "/v1/files/:file_id" || route == "/v1/files/:file_id/content") {
		ctx = service.WithDeepseekGroupFile(ctx, c.Param("file_id"))
	}
	if isMultiGroupModelListing(c) {
		groups, err := keys.ModelListingGroups(ctx, key, accepts)
		if err != nil {
			return nil, err
		}
		c.Set(modelListingGroupsKey, groups)
		return groups[0], nil
	}
	selected, err := keys.SelectRequestGroup(ctx, key, models, kind, subscriptions, accepts, checkBilling)
	if err != nil {
		if balanceDenied && infraerrors.Reason(err) == "NO_ELIGIBLE_API_KEY_GROUP" {
			return nil, infraerrors.Forbidden("INSUFFICIENT_BALANCE", service.InsufficientUserBalanceMessage)
		}
		return nil, err
	}
	c.Request = c.Request.WithContext(service.WithAPIKeyGroupConstraint(ctx, selected))
	SetOpsFallbackAPIKey(c, selected)
	return selected, nil
}

func multiGroupRequestModels(c *gin.Context, key *service.APIKey, tools bool) ([]string, []byte, error) {
	if tools {
		return nil, nil, nil
	}
	var body []byte
	var models []string
	if model := groupModelAllowlistModelFromParams(c); model != "" {
		models = []string{model}
	}
	if c.Request.Method == http.MethodPost || c.Request.Method == http.MethodPut || c.Request.Method == http.MethodPatch {
		var ok bool
		body, ok = readAdmissionRequestBody(c)
		if !ok {
			return nil, nil, infraerrors.BadRequest("INVALID_REQUEST_BODY", "Could not read request body")
		}
		if len(models) == 0 {
			models = requestmodel.FromBodyCandidates(c.FullPath(), c.GetHeader("Content-Type"), body)
		}
	}
	if len(models) == 0 && c.Query("model") != "" {
		models = []string{c.Query("model")}
	}
	if service.IsAPIKeyModelPolicyPath(c.Request.URL.Path) {
		models = service.APIKeyModelCandidates(key, models)
	}
	return models, body, nil
}

func multiGroupEndpointAllows(c *gin.Context, group *service.Group, body []byte, google, tools bool) bool {
	path := c.Request.URL.Path
	if group == nil {
		return false
	}
	if tools {
		return group.Platform == service.PlatformDeepseek || group.Platform == service.PlatformComposite
	}
	if strings.HasPrefix(path, "/antigravity/") && group.Platform != service.PlatformAntigravity {
		return false
	}
	if google && group.Platform != service.PlatformGemini && group.Platform != service.PlatformAntigravity && group.Platform != service.PlatformComposite && !service.PlatformAcceptsGeminiInboundBridge(group.Platform) {
		return false
	}
	if strings.Contains(path, "/cachedContents") && group.Platform != service.PlatformGemini {
		return false
	}
	if strings.Contains(path, "/images/batches") {
		return group.Platform == service.PlatformGemini && group.AllowBatchImageGeneration
	}
	if strings.Contains(path, "/images/") && !service.GroupAllowsImageGeneration(group) {
		return false
	}
	if service.IsExplicitImageGenerationIntent(path, gjson.GetBytes(body, "model").String(), body) && !service.GroupAllowsImageGeneration(group) {
		return false
	}
	if (strings.HasSuffix(path, "/messages") || strings.HasSuffix(path, "/messages/count_tokens")) && group.Platform == service.PlatformOpenAI && !group.AllowMessagesDispatch {
		return false
	}
	if (strings.HasSuffix(path, "/tts") || strings.HasSuffix(path, "/stt") ||
		strings.Contains(path, "/custom-voices") || strings.HasSuffix(path, "/realtime") ||
		strings.HasSuffix(path, "/web_search") || strings.HasSuffix(path, "/x_search")) && group.Platform != service.PlatformGrok {
		return false
	}
	if (strings.HasSuffix(path, "/live") || strings.Contains(path, "/live/") || strings.HasSuffix(path, "/realtime/calls") ||
		strings.HasSuffix(path, "/alpha/search")) && ((group.Platform != service.PlatformOpenAI && group.Platform != service.PlatformComposite) || !group.AllowLive && !strings.HasSuffix(path, "/alpha/search")) {
		return false
	}
	if strings.Contains(path, "/videos") {
		if strings.HasSuffix(path, "/edits") || strings.HasSuffix(path, "/extensions") {
			if group.Platform != service.PlatformGrok {
				return false
			}
		} else if group.Platform != service.PlatformGrok && group.Platform != service.PlatformOpenAI && group.Platform != service.PlatformQwen && group.Platform != service.PlatformComposite {
			return false
		}
	}
	if strings.HasSuffix(path, "/embeddings") && group.Platform != service.PlatformOpenAI {
		return false
	}
	if isResponsesWebSocketRoute(c) && group.Platform != service.PlatformOpenAI && group.Platform != service.PlatformGrok && group.Platform != service.PlatformComposite {
		return false
	}
	if group.ClaudeCodeOnly && !strings.HasSuffix(path, "/messages") && !strings.HasSuffix(path, "/messages/count_tokens") && !strings.HasSuffix(path, "/models") {
		return false
	}
	if group.StreamOnly && c.Request.Method == http.MethodPost {
		if streamOnlyJSONRoutes[c.FullPath()] && !jsonBodyRequestsStream(body) {
			return false
		}
		if streamOnlyGeminiRoutes[c.FullPath()] && strings.HasSuffix(c.Param("modelAction"), ":generateContent") {
			return false
		}
	}
	return true
}
