//go:build unit

package service

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type atomicReplayCache struct {
	BillingCache
	mu           sync.Mutex
	balance      *float64
	subscription *SubscriptionCacheData
	window       *APIKeyRateLimitCacheData
	deltas       int
}

func (s *atomicReplayCache) GetUserBalance(context.Context, int64) (float64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.balance == nil {
		return 0, errors.New("cache miss")
	}
	return *s.balance, nil
}
func (s *atomicReplayCache) SetUserBalance(_ context.Context, _ int64, value float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.balance = &value
	return nil
}
func (s *atomicReplayCache) DeductUserBalance(_ context.Context, _ int64, amount float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deltas++
	if s.balance != nil {
		*s.balance -= amount
	}
	return nil
}
func (s *atomicReplayCache) InvalidateUserBalance(context.Context, int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.balance = nil
	return nil
}
func (s *atomicReplayCache) GetSubscriptionCache(context.Context, int64, int64) (*SubscriptionCacheData, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.subscription == nil {
		return nil, errors.New("cache miss")
	}
	copy := *s.subscription
	return &copy, nil
}
func (s *atomicReplayCache) SetSubscriptionCache(_ context.Context, _, _ int64, value *SubscriptionCacheData) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	copy := *value
	s.subscription = &copy
	return nil
}
func (s *atomicReplayCache) UpdateSubscriptionUsage(_ context.Context, _, _ int64, amount float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deltas++
	if s.subscription != nil {
		s.subscription.DailyUsage += amount
		s.subscription.WeeklyUsage += amount
		s.subscription.MonthlyUsage += amount
	}
	return nil
}
func (s *atomicReplayCache) InvalidateSubscriptionCache(context.Context, int64, int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subscription = nil
	return nil
}
func (s *atomicReplayCache) GetAPIKeyRateLimit(context.Context, int64) (*APIKeyRateLimitCacheData, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.window == nil {
		return nil, errors.New("cache miss")
	}
	copy := *s.window
	return &copy, nil
}
func (s *atomicReplayCache) SetAPIKeyRateLimit(_ context.Context, _ int64, value *APIKeyRateLimitCacheData) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	copy := *value
	s.window = &copy
	return nil
}
func (s *atomicReplayCache) UpdateAPIKeyRateLimitUsage(_ context.Context, _ int64, amount float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deltas++
	if s.window != nil {
		s.window.Usage5h += amount
		s.window.Usage1d += amount
		s.window.Usage7d += amount
	}
	return nil
}
func (s *atomicReplayCache) InvalidateAPIKeyRateLimit(context.Context, int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.window = nil
	return nil
}

type atomicReplayDatabase struct {
	UserRepository
	now time.Time
}

func (s *atomicReplayDatabase) GetByID(context.Context, int64) (*User, error) {
	return &User{ID: 1, Balance: 99}, nil
}

type atomicReplaySubscriptions struct {
	UserSubscriptionRepository
	now time.Time
}

func (s *atomicReplaySubscriptions) GetActiveByUserIDAndGroupID(context.Context, int64, int64) (*UserSubscription, error) {
	return &UserSubscription{Status: "active", ExpiresAt: s.now.Add(time.Hour), DailyUsageUSD: 1, WeeklyUsageUSD: 1, MonthlyUsageUSD: 1, UpdatedAt: s.now}, nil
}
func (s *atomicReplayDatabase) GetRateLimitData(context.Context, int64) (*APIKeyRateLimitData, error) {
	return &APIKeyRateLimitData{Usage5h: 1, Usage1d: 1, Usage7d: 1, Window5hStart: &s.now, Window1dStart: &s.now, Window7dStart: &s.now}, nil
}

// 用真实缓存服务的回源/工作队列控制 T1提交暂停→T2重放DEL→T3回填→T1完成。
func TestAtomicBillingCacheReplayRefillBeforeFirstFinalizeNeverDoubleCounts(t *testing.T) {
	for _, mode := range []string{"balance", "subscription", "simple"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			cache := &atomicReplayCache{}
			database := &atomicReplayDatabase{now: time.Now()}
			svc := NewBillingCacheService(cache, database, &atomicReplaySubscriptions{now: database.now}, nil, nil, nil, &config.Config{}, nil)
			svc.apiKeyRateLimitLoader = database
			t.Cleanup(svc.Stop)
			groupID := int64(4)
			p := &postUsageBillingParams{Cost: &CostBreakdown{ActualCost: 1}, User: &User{ID: 1},
				APIKey:  &APIKey{ID: 2, GroupID: &groupID, RateLimit5h: 10, RateLimit1d: 10, RateLimit7d: 10},
				Account: &Account{ID: 3}, IsSubscriptionBill: mode == "subscription", SimpleModeKeyRateLimitOnly: mode == "simple"}
			deps := &billingDeps{billingCacheService: svc, deferredService: &DeferredService{}}
			committed, resume := make(chan struct{}), make(chan struct{})
			var calls atomic.Int32
			repo := &atomicBillingTestRepo{apply: func(cmd *UsageBillingCommand) (*UsageBillingApplyResult, error) {
				first := calls.Add(1) == 1
				if first {
					close(committed)
					<-resume
				}
				canonical := *cmd.Usage
				canonical.ID = 8
				return &UsageBillingApplyResult{Applied: first, Usage: &canonical}, nil
			}}
			usage := func() *UsageLog {
				return &UsageLog{RequestID: "atomic-cache-order", UserID: 1, APIKeyID: 2, AccountID: 3, ActualCost: 1}
			}
			done := make(chan error, 1)
			go func() { _, err := applyUsageBilling(ctx, "atomic-cache-order", usage(), p, deps, repo); done <- err }()
			<-committed
			_, err := applyUsageBilling(ctx, "atomic-cache-order", usage(), p, deps, repo)
			require.NoError(t, err)
			assertAtomicCacheRefill(t, svc, p, mode)
			require.Eventually(t, func() bool {
				cache.mu.Lock()
				defer cache.mu.Unlock()
				return cache.window != nil && (mode == "simple" || (mode == "subscription" && cache.subscription != nil) || (mode == "balance" && cache.balance != nil))
			}, time.Second, time.Millisecond)
			close(resume)
			require.NoError(t, <-done)
			// Stop排空所有真实缓存任务，迟到的首次请求增量不能藏在队列中。
			svc.Stop()
			assertAtomicCacheRefill(t, svc, p, mode)
			cache.mu.Lock()
			defer cache.mu.Unlock()
			require.Zero(t, cache.deltas)
			if cache.window != nil {
				require.Equal(t, 1.0, cache.window.Usage5h)
			}
			if cache.balance != nil {
				require.Equal(t, 99.0, *cache.balance)
			}
			if cache.subscription != nil {
				require.Equal(t, 1.0, cache.subscription.DailyUsage)
			}
		})
	}
}

func assertAtomicCacheRefill(t *testing.T, svc *BillingCacheService, p *postUsageBillingParams, mode string) {
	t.Helper()
	if mode == "balance" {
		balance, err := svc.GetUserBalance(context.Background(), p.User.ID)
		require.NoError(t, err)
		require.Equal(t, 99.0, balance)
	}
	if mode == "subscription" {
		subscription, err := svc.GetSubscriptionStatus(context.Background(), p.User.ID, *p.APIKey.GroupID)
		require.NoError(t, err)
		require.Equal(t, 1.0, subscription.DailyUsage)
	}
	require.NoError(t, svc.checkAPIKeyRateLimits(context.Background(), p.APIKey))
	window, err := svc.cache.GetAPIKeyRateLimit(context.Background(), p.APIKey.ID)
	require.NoError(t, err)
	require.Equal(t, 1.0, window.Usage5h)
}
