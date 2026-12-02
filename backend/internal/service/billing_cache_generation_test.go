//go:build unit

package service

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type failedGenerationCache struct {
	BillingCache
	mode                string
	legacy, conditional atomic.Int32
}

func (c *failedGenerationCache) BillingCacheGeneration(context.Context, string, int64, int64) (string, error) {
	if c.mode == "capture_error" {
		return "", errors.New("generation unavailable")
	}
	if c.mode == "empty" {
		return "", nil
	}
	return "nonce", nil
}
func (c *failedGenerationCache) GetUserBalance(context.Context, int64) (float64, error) {
	return 0, errors.New("miss")
}
func (c *failedGenerationCache) GetSubscriptionCache(context.Context, int64, int64) (*SubscriptionCacheData, error) {
	return nil, errors.New("miss")
}
func (c *failedGenerationCache) GetAPIKeyRateLimit(context.Context, int64) (*APIKeyRateLimitCacheData, error) {
	return nil, errors.New("miss")
}
func (c *failedGenerationCache) SetUserBalance(context.Context, int64, float64) error {
	c.legacy.Add(1)
	return nil
}
func (c *failedGenerationCache) SetSubscriptionCache(context.Context, int64, int64, *SubscriptionCacheData) error {
	c.legacy.Add(1)
	return nil
}
func (c *failedGenerationCache) SetAPIKeyRateLimit(context.Context, int64, *APIKeyRateLimitCacheData) error {
	c.legacy.Add(1)
	return nil
}
func (c *failedGenerationCache) SetUserBalanceIfGeneration(context.Context, int64, float64, string) error {
	c.conditional.Add(1)
	return errors.New("CAS unavailable")
}
func (c *failedGenerationCache) SetSubscriptionCacheIfGeneration(context.Context, int64, int64, *SubscriptionCacheData, string) error {
	c.conditional.Add(1)
	return errors.New("CAS unavailable")
}
func (c *failedGenerationCache) SetAPIKeyRateLimitIfGeneration(context.Context, int64, *APIKeyRateLimitCacheData, string) error {
	c.conditional.Add(1)
	return errors.New("CAS unavailable")
}

func TestBillingGenerationFailureNeverFallsBackToUnfencedSet(t *testing.T) {
	for _, mode := range []string{"capture_error", "empty", "write_error"} {
		t.Run(mode, func(t *testing.T) {
			cache := &failedGenerationCache{mode: mode}
			database := &atomicReplayDatabase{now: time.Now()}
			svc := NewBillingCacheService(cache, database, &atomicReplaySubscriptions{now: database.now}, nil, nil, nil, &config.Config{}, nil)
			svc.apiKeyRateLimitLoader = database
			t.Cleanup(svc.Stop)
			balance, err := svc.GetUserBalance(context.Background(), 1)
			require.NoError(t, err)
			require.Equal(t, 99.0, balance)
			_, err = svc.GetSubscriptionStatus(context.Background(), 1, 4)
			require.NoError(t, err)
			require.NoError(t, svc.checkAPIKeyRateLimits(context.Background(), &APIKey{ID: 2, RateLimit5h: 10}))
			svc.Stop()
			require.Zero(t, cache.legacy.Load())
			if mode == "write_error" {
				require.Equal(t, int32(3), cache.conditional.Load())
			} else {
				require.Zero(t, cache.conditional.Load())
			}
		})
	}
}
