package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// 代际不设TTL：任何已排队回填都不能在过期后重新匹配旧代际（ABA）。
func billingGenerationKey(key string) string { return key + ":generation" }

var captureBillingGeneration = redis.NewScript(`
local generation = redis.call('GET', KEYS[1])
if not generation then
 generation = ARGV[1]
 redis.call('SET', KEYS[1], generation)
end
return generation
`)

var invalidateBillingGeneration = redis.NewScript(`
redis.call('SET', KEYS[2], ARGV[1])
redis.call('DEL', KEYS[1])
return 1
`)

var setBillingGeneration = redis.NewScript(`
if ARGV[1] == '' or redis.call('GET', KEYS[2]) ~= ARGV[1] then return 0 end
if ARGV[2] == 'string' then
 redis.call('SET', KEYS[1], ARGV[4], 'PX', ARGV[3])
else
 redis.call('DEL', KEYS[1])
 for i=4,#ARGV,2 do redis.call('HSET', KEYS[1], ARGV[i], ARGV[i+1]) end
 redis.call('PEXPIRE', KEYS[1], ARGV[3])
end
return 1
`)

func (c *billingCache) BillingCacheGeneration(ctx context.Context, kind string, id, groupID int64) (string, error) {
	var key string
	switch kind {
	case service.BillingCacheBalanceGeneration:
		key = billingBalanceKey(id)
	case service.BillingCacheSubscriptionGeneration:
		key = billingSubKey(id, groupID)
	case service.BillingCacheRateLimitGeneration:
		key = billingRateLimitKey(id)
	default:
		return "", errors.New("unknown billing cache generation kind")
	}
	return captureBillingGeneration.Run(ctx, c.rdb, []string{billingGenerationKey(key)}, uuid.NewString()).Text()
}

func (c *billingCache) invalidateGeneration(ctx context.Context, key string) error {
	return invalidateBillingGeneration.Run(ctx, c.rdb,
		[]string{key, billingGenerationKey(key)}, uuid.NewString()).Err()
}

func (c *billingCache) setIfGeneration(ctx context.Context, key, generation, kind string, ttl time.Duration, values ...any) error {
	if generation == "" {
		return errors.New("billing cache generation required")
	}
	args := []any{generation, kind, ttl.Milliseconds()}
	args = append(args, values...)
	return setBillingGeneration.Run(ctx, c.rdb, []string{key, billingGenerationKey(key)}, args...).Err()
}

func (c *billingCache) SetUserBalanceIfGeneration(ctx context.Context, id int64, balance float64, generation string) error {
	return c.setIfGeneration(ctx, billingBalanceKey(id), generation, "string", jitteredTTL(), balance)
}

func (c *billingCache) SetSubscriptionCacheIfGeneration(ctx context.Context, id, groupID int64, data *service.SubscriptionCacheData, generation string) error {
	if data == nil {
		return errors.New("billing subscription cache data required")
	}
	return c.setIfGeneration(ctx, billingSubKey(id, groupID), generation, "hash", jitteredTTL(),
		subFieldStatus, data.Status, subFieldExpiresAt, data.ExpiresAt.Unix(), subFieldDailyUsage, data.DailyUsage,
		subFieldWeeklyUsage, data.WeeklyUsage, subFieldMonthlyUsage, data.MonthlyUsage, subFieldVersion, data.Version)
}

func (c *billingCache) SetAPIKeyRateLimitIfGeneration(ctx context.Context, id int64, data *service.APIKeyRateLimitCacheData, generation string) error {
	if data == nil {
		return errors.New("billing rate limit cache data required")
	}
	return c.setIfGeneration(ctx, billingRateLimitKey(id), generation, "hash", rateLimitCacheTTL,
		rateLimitFieldUsage5h, data.Usage5h, rateLimitFieldUsage1d, data.Usage1d, rateLimitFieldUsage7d, data.Usage7d,
		rateLimitFieldWindow5h, data.Window5h, rateLimitFieldWindow1d, data.Window1d, rateLimitFieldWindow7d, data.Window7d)
}
