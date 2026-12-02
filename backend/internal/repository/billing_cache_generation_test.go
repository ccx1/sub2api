//go:build unit

package repository

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

type delayedGenerationCache struct {
	*billingCache
	before, resume chan struct{}
	once           sync.Once
}

func (c *delayedGenerationCache) wait() { c.once.Do(func() { close(c.before); <-c.resume }) }
func (c *delayedGenerationCache) SetUserBalanceIfGeneration(ctx context.Context, id int64, value float64, generation string) error {
	c.wait()
	return c.billingCache.SetUserBalanceIfGeneration(ctx, id, value, generation)
}
func (c *delayedGenerationCache) SetSubscriptionCacheIfGeneration(ctx context.Context, id, group int64, value *service.SubscriptionCacheData, generation string) error {
	c.wait()
	return c.billingCache.SetSubscriptionCacheIfGeneration(ctx, id, group, value, generation)
}
func (c *delayedGenerationCache) SetAPIKeyRateLimitIfGeneration(ctx context.Context, id int64, value *service.APIKeyRateLimitCacheData, generation string) error {
	c.wait()
	return c.billingCache.SetAPIKeyRateLimitIfGeneration(ctx, id, value, generation)
}

type generationUserDB struct {
	service.UserRepository
	balance float64
}

func (d *generationUserDB) GetByID(context.Context, int64) (*service.User, error) {
	return &service.User{ID: 1, Balance: d.balance}, nil
}

type generationSubscriptionDB struct {
	service.UserSubscriptionRepository
	usage float64
}

func (d *generationSubscriptionDB) GetActiveByUserIDAndGroupID(context.Context, int64, int64) (*service.UserSubscription, error) {
	return &service.UserSubscription{Status: "active", ExpiresAt: time.Now().Add(time.Hour), DailyUsageUSD: d.usage, WeeklyUsageUSD: d.usage, MonthlyUsageUSD: d.usage}, nil
}

type generationKeyDB struct {
	service.APIKeyRepository
	usage float64
}

func (d *generationKeyDB) GetRateLimitData(context.Context, int64) (*service.APIKeyRateLimitData, error) {
	now := time.Now()
	return &service.APIKeyRateLimitData{Usage5h: d.usage, Usage1d: d.usage, Usage7d: d.usage, Window5hStart: &now, Window1dStart: &now, Window7dStart: &now}, nil
}

func TestBillingGenerationTwoInstancesRejectPreCommitSnapshotAfterInvalidation(t *testing.T) {
	for _, kind := range []string{service.BillingCacheBalanceGeneration, service.BillingCacheSubscriptionGeneration, service.BillingCacheRateLimitGeneration} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			mr := miniredis.RunT(t)
			r1 := redis.NewClient(&redis.Options{Addr: mr.Addr()})
			r2 := redis.NewClient(&redis.Options{Addr: mr.Addr()})
			t.Cleanup(func() { _ = r1.Close(); _ = r2.Close() })
			stale := &delayedGenerationCache{billingCache: &billingCache{rdb: r1}, before: make(chan struct{}), resume: make(chan struct{})}
			fresh := &billingCache{rdb: r2}
			first := service.NewBillingCacheService(stale, &generationUserDB{balance: 100}, &generationSubscriptionDB{}, &generationKeyDB{}, nil, nil, &config.Config{}, nil)
			second := service.NewBillingCacheService(fresh, &generationUserDB{balance: 99}, &generationSubscriptionDB{usage: 1}, &generationKeyDB{usage: 1}, nil, nil, &config.Config{}, nil)
			t.Cleanup(first.Stop)
			t.Cleanup(second.Stop)
			if kind == service.BillingCacheRateLimitGeneration {
				require.NoError(t, fresh.SetUserBalance(ctx, 1, 99))
			}
			done := make(chan error, 1)
			go func() { done <- generationServiceLoad(first, kind) }()
			select {
			case <-stale.before:
			case <-time.After(time.Second * 3):
				t.Fatal("first instance did not reach delayed Redis CAS")
			}
			// 第二实例在数据库提交后失效，随后回填新的数据库值。
			switch kind {
			case service.BillingCacheBalanceGeneration:
				require.NoError(t, second.InvalidateUserBalance(ctx, 1))
			case service.BillingCacheSubscriptionGeneration:
				require.NoError(t, second.InvalidateSubscription(ctx, 1, 4))
			case service.BillingCacheRateLimitGeneration:
				require.NoError(t, second.InvalidateAPIKeyRateLimit(ctx, 2))
			}
			require.NoError(t, generationServiceLoad(second, kind))
			second.Stop()
			close(stale.resume)
			require.NoError(t, <-done)
			first.Stop()
			switch kind {
			case service.BillingCacheBalanceGeneration:
				value, err := fresh.GetUserBalance(ctx, 1)
				require.NoError(t, err)
				require.Equal(t, 99.0, value)
			case service.BillingCacheSubscriptionGeneration:
				value, err := fresh.GetSubscriptionCache(ctx, 1, 4)
				require.NoError(t, err)
				require.Equal(t, 1.0, value.DailyUsage)
			case service.BillingCacheRateLimitGeneration:
				value, err := fresh.GetAPIKeyRateLimit(ctx, 2)
				require.NoError(t, err)
				require.Equal(t, 1.0, value.Usage5h)
			}
		})
	}
}

func generationServiceLoad(s *service.BillingCacheService, kind string) error {
	ctx := context.Background()
	switch kind {
	case service.BillingCacheBalanceGeneration:
		_, err := s.GetUserBalance(ctx, 1)
		return err
	case service.BillingCacheSubscriptionGeneration:
		_, err := s.GetSubscriptionStatus(ctx, 1, 4)
		return err
	default:
		return s.CheckBillingEligibility(ctx, &service.User{ID: 1}, &service.APIKey{ID: 2, RateLimit5h: 10}, nil, nil, "")
	}
}

func TestBillingGenerationNonceNeverReusesAfterTTLOrKeyLoss(t *testing.T) {
	ctx := context.Background()
	c, mr := newMiniRedisCache(t)
	t.Cleanup(func() { _ = c.rdb.Close() })
	old, err := c.BillingCacheGeneration(ctx, service.BillingCacheBalanceGeneration, 1, 0)
	require.NoError(t, err)
	require.NoError(t, c.InvalidateUserBalance(ctx, 1))
	mr.FastForward(30 * 24 * time.Hour)
	current, err := c.BillingCacheGeneration(ctx, service.BillingCacheBalanceGeneration, 1, 0)
	require.NoError(t, err)
	require.NotEqual(t, old, current)
	require.NoError(t, c.SetUserBalanceIfGeneration(ctx, 1, 100, old))
	_, err = c.GetUserBalance(ctx, 1)
	require.Error(t, err)
	// Redis丢失generation后重建使用新随机nonce，也不能重放先前token。
	require.NoError(t, c.rdb.Del(ctx, billingGenerationKey(billingBalanceKey(1))).Err())
	newGeneration, err := c.BillingCacheGeneration(ctx, service.BillingCacheBalanceGeneration, 1, 0)
	require.NoError(t, err)
	require.NotEqual(t, current, newGeneration)
	require.NoError(t, c.SetUserBalanceIfGeneration(ctx, 1, 100, current))
	_, err = c.GetUserBalance(ctx, 1)
	require.Error(t, err)
	require.Error(t, c.SetUserBalanceIfGeneration(ctx, 1, 100, ""))
}
