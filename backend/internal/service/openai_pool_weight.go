package service

import (
	"context"
	"math"
	"math/rand/v2"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

// OpenAIPoolWeightExtraKey 只影响默认文本调度中健康同优先级账号的首选份额。
const OpenAIPoolWeightExtraKey = "openai_pool_weight"

type openAIPoolWeightDrawKey struct{}

func (s *OpenAIGatewayService) getOpenAIAccountRuntimeStats() *openAIAccountRuntimeStats {
	if s == nil {
		return nil
	}
	s.openaiAccountStatsOnce.Do(func() {
		if s.openaiAccountStats == nil {
			s.openaiAccountStats = newOpenAIAccountRuntimeStats()
		}
	})
	return s.openaiAccountStats
}

func (a *Account) OpenAIPoolWeight() int {
	if a == nil {
		return 1
	}
	weight := parseExtraFloat64(a.Extra[OpenAIPoolWeightExtraKey])
	if math.IsNaN(weight) || math.IsInf(weight, 0) || weight < 1 || math.Trunc(weight) != weight {
		return 1
	}
	return int(min(weight, 10))
}

// 只提升一个首选，后续槽位竞态仍沿用现有顺序和完整准入检查。
func preferWeightedOpenAIAccount(ctx context.Context, candidates []accountWithLoad, penalties map[int64]float64, draw func(int) int) {
	if len(candidates) < 2 || candidates[0].account == nil {
		return
	}
	weight := func(candidate accountWithLoad) int {
		account := candidate.account
		if account == nil || candidate.loadInfo == nil || account.Platform != PlatformOpenAI ||
			account.Priority != candidates[0].account.Priority || penalties[account.ID] > 0 ||
			openAIRPMEffectiveLoad(ctx, account, candidate.loadInfo.LoadRate) >= 80 {
			return 0
		}
		return account.OpenAIPoolWeight()
	}
	peers, total := 0, 0
	for _, candidate := range candidates {
		if shares := weight(candidate); shares > 0 {
			peers++
			total += shares
		}
	}
	if peers < 2 || total == peers {
		return
	}
	pick := draw(total)
	for i, candidate := range candidates {
		pick -= weight(candidate)
		if pick < 0 {
			copy(candidates[1:i+1], candidates[:i])
			candidates[0] = candidate
			return
		}
	}
}

func (s *OpenAIGatewayService) preferWeightedOpenAIPool(ctx context.Context, candidates []accountWithLoad) {
	if _, composite := CompositeRouteSourceFromContext(ctx); composite {
		return
	}
	if group, _ := ctx.Value(ctxkey.Group).(*Group); group != nil && group.Platform == PlatformComposite {
		return
	}
	penalties := make(map[int64]float64)
	if stats := s.getOpenAIAccountRuntimeStats(); stats != nil {
		threshold := s.openAIStickyEscapeConfig().errorRate
		for _, candidate := range candidates {
			if candidate.account == nil {
				continue
			}
			if rate, _, _ := stats.snapshot(candidate.account.ID); rate > threshold {
				penalties[candidate.account.ID] = rate
			}
		}
	}
	draw := rand.IntN
	if override, ok := ctx.Value(openAIPoolWeightDrawKey{}).(func(int) int); ok && override != nil {
		draw = override
	}
	preferWeightedOpenAIAccount(ctx, candidates, penalties, draw)
}
