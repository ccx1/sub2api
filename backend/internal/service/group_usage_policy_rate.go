package service

import (
	"context"
	"log/slog"
	"math"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

func (s *GroupUsagePolicyService) ResolveRate(ctx context.Context, userID, groupID int64, rate float64) float64 {
	if s == nil {
		return rate
	}
	if group, _ := ctx.Value(ctxkey.Group).(*Group); group != nil && group.ID == groupID && group.UsagePolicyEvaluated {
		if group.UsageQualifiedRate != nil {
			return math.Min(rate, *group.UsageQualifiedRate)
		}
		return rate
	}
	state, err := s.State(ctx, userID, groupID, rate)
	if err != nil {
		slog.Warn("group_usage_rate_unavailable", "user_id", userID, "group_id", groupID, "error", err)
		return rate
	}
	return state.RateMultiplier
}
