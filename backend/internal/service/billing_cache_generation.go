package service

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

const (
	BillingCacheBalanceGeneration      = "balance"
	BillingCacheSubscriptionGeneration = "subscription"
	BillingCacheRateLimitGeneration    = "rate_limit"
)

// BillingCacheGenerationFence 是 Redis 生产缓存的可选跨实例回填屏障。
// 先取代际再查数据库；失效改变代际，迟到的回填只能被原子丢弃。
type BillingCacheGenerationFence interface {
	BillingCacheGeneration(context.Context, string, int64, int64) (string, error)
	SetUserBalanceIfGeneration(context.Context, int64, float64, string) error
	SetSubscriptionCacheIfGeneration(context.Context, int64, int64, *SubscriptionCacheData, string) error
	SetAPIKeyRateLimitIfGeneration(context.Context, int64, *APIKeyRateLimitCacheData, string) error
}

func (s *BillingCacheService) cacheGeneration(ctx context.Context, kind string, id, groupID int64) string {
	if fence, ok := s.cache.(BillingCacheGenerationFence); ok {
		generation, err := fence.BillingCacheGeneration(ctx, kind, id, groupID)
		if err != nil {
			logger.LegacyPrintf("service.billing_cache", "Warning: billing cache generation unavailable kind=%s id=%d: %v", kind, id, err)
			return ""
		}
		return generation
	}
	return ""
}

func (s *BillingCacheService) writeFencedBalance(ctx context.Context, id int64, balance float64, generation string) {
	if fence, ok := s.cache.(BillingCacheGenerationFence); ok {
		if generation != "" {
			if err := fence.SetUserBalanceIfGeneration(ctx, id, balance, generation); err != nil {
				logger.LegacyPrintf("service.billing_cache", "Warning: fenced balance cache refill failed user=%d: %v", id, err)
			}
		}
		return
	}
	s.setBalanceCache(ctx, id, balance)
}

func (s *BillingCacheService) writeFencedSubscription(ctx context.Context, task cacheWriteTask) {
	if fence, ok := s.cache.(BillingCacheGenerationFence); ok {
		if task.generation != "" {
			if err := fence.SetSubscriptionCacheIfGeneration(ctx, task.userID, task.groupID,
				s.convertToPortsData(task.subscriptionData), task.generation); err != nil {
				logger.LegacyPrintf("service.billing_cache", "Warning: fenced subscription cache refill failed user=%d group=%d: %v", task.userID, task.groupID, err)
			}
		}
		return
	}
	s.setSubscriptionCache(ctx, task.userID, task.groupID, task.subscriptionData)
}

func (s *BillingCacheService) writeFencedRateLimit(ctx context.Context, id int64, data *APIKeyRateLimitCacheData, generation string) {
	if fence, ok := s.cache.(BillingCacheGenerationFence); ok {
		if generation != "" {
			if err := fence.SetAPIKeyRateLimitIfGeneration(ctx, id, data, generation); err != nil {
				logger.LegacyPrintf("service.billing_cache", "Warning: fenced rate cache refill failed key=%d: %v", id, err)
			}
		}
		return
	}
	_ = s.cache.SetAPIKeyRateLimit(ctx, id, data)
}
