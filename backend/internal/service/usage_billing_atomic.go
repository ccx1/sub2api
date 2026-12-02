package service

import (
	"context"
	"errors"
)

// 首次成功、重放与提交结果未知统一只失效缓存；任一路径均不再叠加增量。
func invalidateAtomicUsageReplay(ctx context.Context, p *postUsageBillingParams, deps *billingDeps) error {
	cacheCtx, cancel := detachedBillingContext(ctx)
	defer cancel()
	if auth, ok := p.APIKeyService.(apiKeyAuthCacheInvalidator); ok && p.APIKey != nil {
		auth.InvalidateAuthCacheByKey(cacheCtx, p.APIKey.Key)
	}
	cache := deps.billingCacheService
	if cache == nil {
		return nil
	}
	var failures []error
	if !p.SimpleModeKeyRateLimitOnly && !IsExclusivePrivateRequest(p.APIKey) && p.User != nil {
		if p.IsSubscriptionBill && p.APIKey != nil && p.APIKey.GroupID != nil {
			failures = append(failures, cache.InvalidateSubscription(cacheCtx, p.User.ID, *p.APIKey.GroupID))
		} else {
			failures = append(failures, cache.InvalidateUserBalance(cacheCtx, p.User.ID))
		}
	}
	if p.APIKey != nil {
		failures = append(failures, cache.InvalidateAPIKeyRateLimit(cacheCtx, p.APIKey.ID))
	}
	err := errors.Join(failures...)
	if err != nil {
		InflightReservationFromContext(ctx).RetainUntilExpiry()
	}
	return err
}
