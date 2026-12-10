package service

import (
	"context"
	"math"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

// 只观测候选与负载，不占槽、不更新账号状态，也不获取或绑定票据。
func (s *GatewayService) ProbeAPIKeyGroup(ctx context.Context, group *Group, model, kind string) (APIKeyGroupAvailability, error) {
	if group == nil {
		return APIKeyGroupAvailability{}, nil
	}
	ctx = s.withGroupContext(ctx, group)
	ctx = WithAPIKeyGroupConstraint(ctx, &APIKey{GroupID: &group.ID})
	ctx = context.WithValue(ctx, apiKeyGroupProbeKey{}, true)
	platform, forced := PlatformDeepseek, true
	fileOwner, err := s.apiKeyGroupFileOwner(ctx)
	if err != nil {
		return APIKeyGroupAvailability{}, err
	}
	fileIDs, _ := ctx.Value(apiKeyRequestFilesKey{}).([]string)
	if fileID, ok := ctx.Value(deepseekGroupFileKey{}).(string); ok {
		fileIDs = []string{fileID}
	}
	if kind == DeepseekToolsGroupKind {
		if group.Platform != PlatformDeepseek && group.Platform != PlatformComposite {
			return APIKeyGroupAvailability{}, nil
		}
	} else {
		var err error
		if group.Platform != PlatformComposite {
			ctx, platform, forced, err = s.resolvePlatform(ctx, &group.ID, group, model)
		}
		if err != nil {
			return APIKeyGroupAvailability{}, nil
		}
		if group.Platform == PlatformComposite {
			request, _ := ctx.Value(apiKeyGroupRequestKey{}).(apiKeyGroupRequest)
			decision, ok, err := s.resolveCompositeRouteDecision(ctx, group, model, request.endpoint)
			if err != nil || !ok {
				return APIKeyGroupAvailability{}, err
			}
			ctx = WithCompositeRouteDecision(ctx, decision)
			if !isCompositePoolDecision(decision) {
				model = decision.UpstreamModel
				platform, forced = decision.TargetPlatform, false
			} else {
				platform, forced = PlatformComposite, false
			}
		}
	}
	var allowed bool
	model, allowed = apiKeyMessagesDispatchProbeModel(ctx, group, model)
	if !allowed {
		return APIKeyGroupAvailability{}, nil
	}
	if len(fileIDs) > 0 && (kind == DeepseekToolsGroupKind || platform == PlatformDeepseek) {
		userID, _ := ctx.Value(ctxkey.UserID).(int64)
		binding, err := lookupDeepseekFileBinding(ctx, s.cache, userID, fileIDs)
		if err != nil {
			return APIKeyGroupAvailability{}, err
		}
		fileOwner = binding.accountID
	}
	if s.settingService != nil {
		ctx = withOpenAIQuotaAutoPauseSettings(ctx, s.settingService.GetOpenAIQuotaAutoPauseSettings(ctx))
	}
	if kind == "token" {
		ctx, _ = WithGatewayTokenRequestPricing(ctx)
		ctx = s.withGatewayProfitControlGate(ctx, &group.ID)
	}
	if s.checkChannelPricingRestriction(ctx, &group.ID, model) {
		return APIKeyGroupAvailability{}, nil
	}
	accounts, _, err := s.listSchedulableAccounts(ctx, &group.ID, platform, forced)
	if err != nil {
		return APIKeyGroupAvailability{}, err
	}
	ctx = s.withWindowCostPrefetch(ctx, accounts)
	ctx = s.withRPMPrefetch(ctx, accounts)
	eligible := make([]AccountWithConcurrency, 0, len(accounts))
	for i := range accounts {
		account := &accounts[i]
		if fileOwner != 0 && fileOwner != account.ID {
			continue
		}
		if len(fileIDs) > 0 && account.Platform == PlatformDeepseek && fileOwner == 0 {
			userID, _ := ctx.Value(ctxkey.UserID).(int64)
			binding, err := lookupDeepseekFileBinding(ctx, s.cache, userID, fileIDs)
			if err != nil || binding.accountID != account.ID {
				continue
			}
		}
		if !accountAllowedByAPIKeyGroup(ctx, account) || !s.isAccountSchedulableForSelection(account) ||
			s.apiKeyGroupProbeThresholdBlocked(ctx, account, model) ||
			!apiKeyGroupAccountAllowsRequest(ctx, group, account, model) ||
			!s.isGatewayAccountProfitEligible(ctx, account) ||
			group.RequirePrivacySet && !account.IsPrivacySet() ||
			model != "" && !s.gatewaySchedulingModelSupported(ctx, account, model) ||
			!s.isAccountSchedulableForModelSelection(ctx, account, model) ||
			!s.isAccountSchedulableForQuota(account) || !s.isAccountSchedulableForWindowCost(ctx, account, false) ||
			!s.isAccountSchedulableForRPM(ctx, account, false) ||
			s.isUpstreamModelRestrictedByChannel(ctx, group.ID, account, model) {
			continue
		}
		if kind == DeepseekToolsGroupKind && (!account.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityDeepseekTools) ||
			fileOwner != 0 && fileOwner != account.ID) {
			continue
		}
		eligible = append(eligible, AccountWithConcurrency{ID: account.ID, MaxConcurrency: account.Concurrency})
	}
	return s.probeAPIKeyGroupLoad(ctx, eligible)
}

type apiKeyGroupProbeKey struct{}

func (s *GatewayService) apiKeyGroupProbeThresholdBlocked(ctx context.Context, account *Account, model string) bool {
	if s.rateLimitService == nil || s.rateLimitService.settingService == nil {
		return false
	}
	now := time.Now()
	thresholds := s.rateLimitService.settingService.GetAccountSchedulingThresholds(ctx)
	decision := EvaluateAccountSchedulingThreshold(account, thresholds, now)
	if isAnthropicFableModel(model) && !decision.ShouldPause {
		decision = evaluateAnthropicFableSchedulingThreshold(account, thresholds, now)
	}
	return decision.ShouldPause && decision.Until != nil && decision.Until.After(now)
}

func (s *GatewayService) probeAPIKeyGroupLoad(ctx context.Context, eligible []AccountWithConcurrency) (APIKeyGroupAvailability, error) {
	if len(eligible) == 0 {
		return APIKeyGroupAvailability{}, nil
	}
	if s.concurrencyService == nil {
		return APIKeyGroupAvailability{Available: true}, nil
	}
	loads, err := s.concurrencyService.GetAccountsLoadBatch(ctx, eligible)
	if err != nil {
		return APIKeyGroupAvailability{}, err
	}
	minLoad := math.Inf(1)
	for _, account := range eligible {
		if account.MaxConcurrency <= 0 {
			return APIKeyGroupAvailability{Available: true}, nil
		}
		if load, ok := loads[account.ID]; ok && load != nil {
			minLoad = math.Min(minLoad, float64(load.CurrentConcurrency)/float64(account.MaxConcurrency))
		}
	}
	if math.IsInf(minLoad, 1) {
		return APIKeyGroupAvailability{}, nil
	}
	return APIKeyGroupAvailability{Available: true, Busy: minLoad >= 1, Load: minLoad}, nil
}
