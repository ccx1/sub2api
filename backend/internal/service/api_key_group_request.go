package service

import (
	"context"
	"strings"

	"github.com/tidwall/gjson"
)

type apiKeyGroupRequestKey struct{}
type apiKeyGroupRequest struct {
	path, endpoint string
	body           []byte
}

func notifyOpenAIAutoResetForRequest(ctx context.Context, accountID int64) {
	if probe, _ := ctx.Value(apiKeyGroupProbeKey{}).(bool); !probe {
		notifyOpenAIAutoResetFromScheduler(accountID)
	}
}

// 只保存有界请求体，候选探测与最终转发共享端点语义。
func WithAPIKeyGroupRequest(ctx context.Context, path string, body []byte) context.Context {
	endpoint := CompositeRouteEndpointAny
	switch {
	case strings.Contains(path, "/messages/count_tokens"):
		endpoint = CompositeRouteEndpointCountTokens
	case strings.Contains(path, "/messages"):
		endpoint = CompositeRouteEndpointMessages
	case strings.Contains(path, "/responses"), strings.Contains(path, "/alpha/search"), strings.Contains(path, "/realtime/calls"), strings.HasSuffix(path, "/live"):
		endpoint = CompositeRouteEndpointResponses
	case strings.Contains(path, "/chat/completions"):
		endpoint = CompositeRouteEndpointChatCompletions
	case strings.Contains(path, "/embeddings"):
		endpoint = CompositeRouteEndpointEmbeddings
	case strings.Contains(path, "/images/"):
		endpoint = CompositeRouteEndpointImages
	case strings.Contains(path, "/v1beta/"):
		endpoint = CompositeRouteEndpointGemini
	}
	ctx = WithOpenAIImageGenerationRequest(ctx, gjson.GetBytes(body, "model").String(), body)
	if endpoint == CompositeRouteEndpointImages {
		ctx = WithOpenAIImagesEndpoint(WithOpenAIImageGenerationIntent(ctx))
	}
	if size := gjson.GetBytes(body, "size").String(); size != "" {
		ctx = WithOpenAIImageSizeRouting(ctx, size)
		if tier, explicit := ClassifyImageBillingTier(size); explicit {
			ctx = context.WithValue(ctx, openAIImageSizePassCtxKey{}, &openAIImageSizePass{tier: tier})
		}
	}
	return context.WithValue(ctx, apiKeyGroupRequestKey{}, apiKeyGroupRequest{path, endpoint, body})
}

func apiKeyGroupAccountAllowsRequest(ctx context.Context, group *Group, account *Account, model string) bool {
	if !account.IsModelAllowedInGroup(&group.ID, model) {
		return false
	}
	request, _ := ctx.Value(apiKeyGroupRequestKey{}).(apiKeyGroupRequest)
	if strings.Contains(request.path, "/images/batches") {
		return account.Platform == PlatformGemini && account.Type == AccountTypeAPIKey
	}
	if (request.endpoint == CompositeRouteEndpointMessages || request.endpoint == CompositeRouteEndpointCountTokens) &&
		account.Platform == PlatformOpenAI && !group.AllowMessagesDispatch {
		return false
	}
	var capability OpenAIEndpointCapability
	compact := strings.Contains(request.path, "/responses/compact")
	switch {
	case strings.Contains(request.path, "/alpha/search"):
		capability = OpenAIEndpointCapabilityAlphaSearch
	case strings.Contains(request.path, "/realtime/calls"), strings.HasSuffix(request.path, "/live"):
		capability = OpenAIEndpointCapabilityLive
	case request.endpoint == CompositeRouteEndpointResponses:
		capability = OpenAIEndpointCapabilityChatCompletions
		if account.Platform == PlatformOpenAI {
			native := gjson.GetBytes(request.body, "stream").Bool() && HasCompactionTriggerInInput(request.body)
			if compact || native || OpenAIImageGenerationIntentFromContext(ctx) {
				capability = OpenAIEndpointCapabilityResponses
			}
			if native && !compact && !OpenAIImageGenerationIntentFromContext(ctx) {
				capability = OpenAIEndpointCapabilityResponsesCompact
			}
		}
	case request.endpoint == CompositeRouteEndpointChatCompletions:
		capability = OpenAIEndpointCapabilityChatCompletions
	case request.endpoint == CompositeRouteEndpointEmbeddings:
		capability = OpenAIEndpointCapabilityEmbeddings
	case request.endpoint == CompositeRouteEndpointImages:
		if account.Platform == PlatformGrok {
			capability = OpenAIEndpointCapabilityGrokMediaGeneration
		} else {
			return accountSupportsOpenAICapabilitiesForRequest(ctx, account, model, "", OpenAIImagesCapabilityBasic) && !apiKeyImageSizeBlocked(ctx, account)
		}
	case strings.Contains(request.path, "/videos"):
		if account.Platform == PlatformGrok {
			capability = OpenAIEndpointCapabilityGrokMediaGeneration
		} else {
			capability = OpenAIEndpointCapabilityVideos
		}
	}
	if account.IsOpenAICompatible() {
		if !accountSupportsOpenAICapabilitiesForRequest(ctx, account, model, capability, "") || compact && openAICompactSupportTier(account) == 0 {
			return false
		}
		if paused, _ := shouldAutoPauseOpenAIAccountByQuota(ctx, account); paused {
			return false
		}
		if paused, _ := shouldAutoPauseGrokAccountByQuota(account); paused {
			return false
		}
		if apiKeyImageSizeBlocked(ctx, account) {
			return false
		}
	}
	return true
}

func apiKeyImageSizeBlocked(ctx context.Context, account *Account) bool {
	blocked, _ := openAIImageSizeVetoReason(ctx, account)
	return blocked
}

func apiKeyMessagesDispatchProbeModel(ctx context.Context, group *Group, model string) (string, bool) {
	request, _ := ctx.Value(apiKeyGroupRequestKey{}).(apiKeyGroupRequest)
	if request.endpoint != CompositeRouteEndpointMessages && request.endpoint != CompositeRouteEndpointCountTokens {
		return model, true
	}
	platform := group.Platform
	if platform == PlatformComposite {
		if targets := CompositeCandidatePlatformsFromContext(ctx); len(targets) > 0 {
			for _, target := range targets {
				if target == PlatformGrok || IsMultiProtocolAPIKeyProvider(target) {
					return model, true
				}
			}
			if !group.AllowMessagesDispatch {
				return model, true
			}
			platform = PlatformOpenAI
		} else if resolved, ok := ResolvedTargetPlatformFromContext(ctx); ok {
			platform = resolved
		}
		if platform == PlatformGrok || IsMultiProtocolAPIKeyProvider(platform) {
			return model, true
		}
	}
	if platform != PlatformOpenAI && platform != PlatformGrok {
		return model, true
	}
	if platform == PlatformOpenAI && !group.AllowMessagesDispatch {
		return model, false
	}
	if mapped := group.ResolveMessagesDispatchModel(model); mapped != "" {
		return mapped, true
	}
	return model, true
}
