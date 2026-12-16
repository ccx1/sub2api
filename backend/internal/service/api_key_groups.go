package service

import (
	"context"
	"errors"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"sort"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type APIKeyGroupAvailability struct {
	Available bool
	Busy      bool
	Load      float64
}

type APIKeyGroupRouter interface {
	ProbeAPIKeyGroup(context.Context, *Group, string, string) (APIKeyGroupAvailability, error)
}

func (s *APIKeyService) SetContinuationGroupResolver(resolve func(context.Context, *APIKey, string) (int64, error)) {
	s.continuationGroup = resolve
}

func (s *APIKeyService) SelectContinuationGroup(ctx context.Context, key *APIKey, responseID string) (*APIKey, error) {
	if s.continuationGroup == nil {
		return nil, ErrAPIKeyGroupPolicyUnavailable
	}
	id, err := s.continuationGroup(ctx, key, responseID)
	if err != nil {
		return nil, err
	}
	selected, err := s.PinAPIKeyGroup(ctx, key, id)
	if err != nil {
		return nil, err
	}
	if !selected.Group.IsSubscriptionType() && !IsExclusivePrivateRequest(selected) {
		selected.AgentPricing, err = s.CaptureAgentBillingTerms(ctx, selected.UserID, id)
	}
	return selected, err
}

func (s *APIKeyService) SetGroupRouter(router APIKeyGroupRouter) { s.groupRouter = router }

func (s *APIKeyService) apiKeyWithGroup(ctx context.Context, key *APIKey, group *Group) (*APIKey, error) {
	if key == nil || key.User == nil || group == nil {
		return nil, ErrGroupNotAllowed
	}
	copyKey, copyUser := *key, *key.User
	groupCopy := *group
	groupCopy.FallbackGroupID, groupCopy.FallbackGroupIDOnInvalidRequest = nil, nil
	group = &groupCopy
	copyKey.User = &copyUser
	copyKey.GroupIDs = key.ConfiguredGroupIDs()
	copyKey.ModelMapping = maps.Clone(key.ModelMapping)
	copyKey.GroupID, copyKey.Group, copyKey.AgentPricing = &group.ID, group, nil
	copyUser.UserGroupRPMOverride, copyUser.UserGroupDeniedModels = nil, nil
	copyUser.UserGroupRPMOverrideGroupID = 0
	if s.userGroupRateRepo != nil {
		override, err := s.userGroupRateRepo.GetRPMOverrideByUserAndGroup(ctx, key.UserID, group.ID)
		if err != nil {
			return nil, err
		}
		copyUser.UserGroupRPMOverride, copyUser.UserGroupRPMOverrideGroupID = override, group.ID
		if err := s.loadUserGroupDeniedModels(ctx, &copyKey); err != nil {
			return nil, err
		}
	}
	if err := s.PrepareGroupUsagePolicy(ctx, &copyKey); err != nil {
		return nil, err
	}
	return &copyKey, nil
}

func (s *APIKeyService) PinAPIKeyGroup(ctx context.Context, key *APIKey, id int64) (*APIKey, error) {
	key, err := s.ApplyGroupPolicy(ctx, key)
	if err != nil {
		return nil, err
	}
	if key == nil || !slices.Contains(key.ConfiguredGroupIDs(), id) {
		return nil, infraerrors.Forbidden("API_KEY_GROUP_CHANGED", "API key groups changed; please retry")
	}
	group, err := s.groupRepo.GetByIDLite(ctx, id)
	if err != nil {
		return nil, err
	}
	if group == nil || !group.IsActive() || key.User == nil || !s.canUserBindGroup(ctx, key.User, group) {
		return nil, ErrGroupNotAllowed
	}
	return s.apiKeyWithGroup(ctx, key, group)
}

// 每个分组独立检查权限与模型限制；目录读取不占账号槽、不触发恢复或计费。
func (s *APIKeyService) ModelListingGroups(ctx context.Context, key *APIKey, accepts func(*APIKey) bool) ([]*APIKey, error) {
	key, err := s.ApplyGroupPolicy(ctx, key)
	if err != nil {
		return nil, err
	}
	return s.modelListingGroups(ctx, key, accepts)
}

func (s *APIKeyService) modelListingGroups(ctx context.Context, key *APIKey, accepts func(*APIKey) bool) ([]*APIKey, error) {
	if key == nil || key.User == nil || s.groupRepo == nil {
		return nil, ErrAPIKeyGroupPolicyUnavailable
	}
	out := make([]*APIKey, 0, len(key.ConfiguredGroupIDs()))
	for _, id := range key.ConfiguredGroupIDs() {
		group, err := s.groupRepo.GetByIDLite(ctx, id)
		if errors.Is(err, ErrGroupNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if group == nil || !group.IsActive() || !ExclusiveOwnerGroupAllowed(group, key.UserID) {
			continue
		}
		if group.IsSubscriptionType() {
			if s.userSubRepo == nil {
				return nil, ErrAPIKeyGroupPolicyUnavailable
			}
			sub, err := s.userSubRepo.GetActiveByUserIDAndGroupID(ctx, key.UserID, id)
			if errors.Is(err, ErrSubscriptionNotFound) || errors.Is(err, ErrSubscriptionExpired) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if sub == nil || !sub.IsActive() {
				continue
			}
		} else if !key.User.CanBindGroup(id, group.IsExclusive) {
			continue
		}
		candidate, err := s.apiKeyWithGroup(ctx, key, group)
		if errors.Is(err, ErrGroupUsageInactive) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if accepts == nil || accepts(candidate) {
			out = append(out, candidate)
		}
	}
	if len(out) == 0 {
		return nil, infraerrors.Forbidden("NO_ELIGIBLE_API_KEY_GROUP", "No selected group permits this request")
	}
	return out, nil
}

type apiKeyGroupCandidate struct {
	key          *APIKey
	rate         float64
	availability APIKeyGroupAvailability
}

func (s *APIKeyService) groupCandidateRate(ctx context.Context, key *APIKey, kind string, now time.Time) (float64, error) {
	rate := key.Group.RateMultiplier
	if s.userGroupRateRepo != nil {
		override, err := s.userGroupRateRepo.GetByUserAndGroup(ctx, key.UserID, key.Group.ID)
		if err != nil {
			return 0, err
		}
		if override != nil {
			rate = *override
		}
	}
	rate = applyGroupUsageRateSnapshot(key, rate)
	switch kind {
	case DeepseekToolsGroupKind:
	case "image":
		rate = resolveImageRateMultiplier(key, rate)
	case "video":
		rate = resolveVideoRateMultiplier(key, rate)
	default:
		rate *= key.Group.PeakMultiplierAt(now)
	}
	if !key.Group.IsSubscriptionType() && !IsExclusivePrivateRequest(key) {
		terms, err := s.CaptureAgentBillingTerms(ctx, key.UserID, key.Group.ID)
		if err != nil {
			return 0, err
		}
		key.AgentPricing = terms
		if terms != nil {
			base := applyGroupUsageRateSnapshot(key, terms.CustomerRateMultiplier)
			switch kind {
			case DeepseekToolsGroupKind:
			case "image":
				base = resolveImageRateMultiplier(key, base)
			case "video":
				base = resolveVideoRateMultiplier(key, base)
			default:
				base *= key.Group.PeakMultiplierAt(now)
			}
			rate = base * terms.SellMultiplier
		}
	}
	return rate, nil
}

// 选组只生成请求快照，容量预订、订阅维护与最终扣费仍由原准入链执行。
func (s *APIKeyService) SelectRequestGroup(ctx context.Context, key *APIKey, models []string, kind string, subscriptions *SubscriptionService, accepts func(*APIKey) bool, checkBilling bool) (*APIKey, error) {
	key, err := s.ApplyGroupPolicy(ctx, key)
	if err != nil || key == nil || len(key.ConfiguredGroupIDs()) < 2 {
		return key, err
	}
	if s.groupRouter == nil {
		return nil, infraerrors.ServiceUnavailable("MULTI_GROUP_ROUTING_UNAVAILABLE", "Multi-group routing is unavailable")
	}
	groups, err := s.modelListingGroups(ctx, key, nil)
	if err != nil {
		return nil, err
	}
	candidates := make([]apiKeyGroupCandidate, 0, len(groups))
	var lastErr error
	for _, candidate := range groups {
		if !apiKeyCandidateAllowsModels(candidate, models) || accepts != nil && !accepts(candidate) {
			continue
		}
		if checkBilling && candidate.Group.IsSubscriptionType() && subscriptions != nil {
			sub, err := s.userSubRepo.GetActiveByUserIDAndGroupID(ctx, key.UserID, candidate.Group.ID)
			if err != nil {
				lastErr = err
				continue
			}
			if sub == nil {
				continue
			}
			copySub := *sub
			if _, err := subscriptions.ValidateAndCheckLimits(&copySub, candidate.Group); err != nil {
				lastErr = err
				continue
			}
		}
		rate, err := s.groupCandidateRate(ctx, candidate, kind, time.Now())
		if err != nil {
			return nil, err
		}
		if !math.IsNaN(rate) && !math.IsInf(rate, 0) && rate >= 0 {
			candidates = append(candidates, apiKeyGroupCandidate{key: candidate, rate: rate})
		}
	}
	if len(candidates) == 0 {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, infraerrors.Forbidden("NO_ELIGIBLE_API_KEY_GROUP", "No selected group permits this request")
	}
	rand.Shuffle(len(candidates), func(i, j int) { candidates[i], candidates[j] = candidates[j], candidates[i] })
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].rate < candidates[j].rate })
	var best *apiKeyGroupCandidate
	for i := range candidates {
		candidate := &candidates[i]
		model := ""
		if len(models) > 0 {
			model = models[0]
		}
		probeCtx := WithAPIKeyGroupConstraint(ctx, candidate.key)
		probeCtx = WithAgentBillingTerms(probeCtx, candidate.key.AgentPricing)
		availability, err := s.groupRouter.ProbeAPIKeyGroup(probeCtx, candidate.key.Group, model, kind)
		if err != nil {
			lastErr = err
			continue
		}
		candidate.availability = availability
		if availability.Available && (best == nil || apiKeyGroupLess(*candidate, *best)) {
			best = candidate
		}
	}
	if best == nil {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, infraerrors.ServiceUnavailable("NO_AVAILABLE_API_KEY_GROUP", "No selected group currently has available accounts")
	}
	return best.key, nil
}

func apiKeyCandidateAllowsModels(key *APIKey, models []string) bool {
	for _, model := range models {
		if key.Group.ModelAllowlistEnabled() && !key.Group.ModelAllowlist.Allows(model) {
			return false
		}
	}
	return FirstUserGroupDeniedModel(key.DeniedModelsInGroup(), models) == ""
}

func APIKeyGroupAllowsRequestModels(key *APIKey, models []string) bool {
	return key != nil && key.Group != nil && apiKeyCandidateAllowsModels(key, models)
}

func apiKeyGroupLess(a, b apiKeyGroupCandidate) bool {
	if a.availability.Busy != b.availability.Busy {
		return !a.availability.Busy
	}
	if a.rate != b.rate {
		return a.rate < b.rate
	}
	return a.availability.Load < b.availability.Load
}
