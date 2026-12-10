package service

import (
	"context"
	"fmt"
	"math"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

func (s *APIKeyService) SetGroupUsagePolicy(policy *GroupUsagePolicyService) {
	s.groupUsagePolicy = policy
}

func (s *APIKeyService) CheckGroupUsagePolicy(ctx context.Context, userID int64, group *Group) (GroupUsagePolicyState, error) {
	if s == nil || s.groupUsagePolicy == nil || group == nil {
		return GroupUsagePolicyState{}, nil
	}
	state, err := s.groupUsagePolicy.State(ctx, userID, group.ID, group.RateMultiplier)
	if err != nil {
		return state, fmt.Errorf("load group usage policy: %w", err)
	}
	if state.Hidden {
		return state, ErrGroupUsageInactive
	}
	return state, nil
}

// PrepareGroupUsagePolicy runs after authorization, including fresh WS turns.
// Clone the group: auth-cache objects and unrelated users must never be mutated.
func (s *APIKeyService) PrepareGroupUsagePolicy(ctx context.Context, key *APIKey) error {
	if s == nil || s.groupUsagePolicy == nil || key == nil || key.Group == nil {
		return nil
	}
	state, err := s.CheckGroupUsagePolicy(ctx, key.UserID, key.Group)
	if err != nil {
		return err
	}
	group := *key.Group
	group.UsageQualifiedRate = state.qualifiedRate
	group.UsagePolicyEvaluated = true
	key.Group = &group
	return nil
}

func withGroupUsagePolicySnapshot(ctx context.Context, key *APIKey) context.Context {
	if key != nil && key.Group != nil && key.Group.UsagePolicyEvaluated {
		return context.WithValue(ctx, ctxkey.Group, key.Group)
	}
	return ctx
}

func (s *APIKeyService) filterUsagePolicyGroups(ctx context.Context, userID int64, groups []Group) ([]Group, error) {
	if s == nil || s.groupUsagePolicy == nil {
		return groups, nil
	}
	out := make([]Group, 0, len(groups))
	for _, group := range groups {
		state, err := s.groupUsagePolicy.State(ctx, userID, group.ID, group.RateMultiplier)
		if err != nil {
			return nil, err
		}
		if !state.Hidden {
			group.UsageQualifiedRate = state.qualifiedRate
			out = append(out, group)
		}
	}
	return out, nil
}

func applyGroupUsageRateSnapshot(key *APIKey, multiplier float64) float64 {
	if key != nil && key.Group != nil && key.Group.UsageQualifiedRate != nil {
		return math.Min(multiplier, *key.Group.UsageQualifiedRate)
	}
	return multiplier
}
