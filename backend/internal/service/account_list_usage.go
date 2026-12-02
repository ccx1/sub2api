package service

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"golang.org/x/sync/singleflight"
)

type accountListStatsReader interface {
	GetAccountListStatsBatch(context.Context, []int64, time.Time, time.Time) (map[int64]*usagestats.AccountStats, error)
}

type accountLifetimeEntry struct {
	stats   *usagestats.AccountStats
	asOf    time.Time
	retryAt time.Time
	failed  bool
}

type accountListStatsCache struct {
	flight   singleflight.Group
	mu       sync.Mutex
	lifetime map[int64]accountLifetimeEntry
	busy     bool
}

// ValidateTodayStatsAccess 在读取共享快照前执行，不允许缓存命中跳过授权。
func (s *AccountUsageService) ValidateTodayStatsAccess(ctx context.Context, ids []int64) error {
	if len(ids) > 1000 {
		return fmt.Errorf("too many account statistics IDs (maximum 1000)")
	}
	if adminaccess.RestrictedFromContext(ctx) == nil {
		return nil
	}
	if len(ids) > 100 {
		return fmt.Errorf("账户数量超过限制")
	}
	for _, id := range ids {
		if err := scopedAccountIDAccess(ctx, s.accountRepo, id, "accounts.stats.read", false); err != nil {
			return err
		}
	}
	return nil
}

func (s *AccountUsageService) GetTodayStatsBatch(ctx context.Context, ids []int64) (map[int64]*WindowStats, error) {
	if err := s.ValidateTodayStatsAccess(ctx, ids); err != nil {
		return nil, err
	}
	unique := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			unique = append(unique, id)
			seen[id] = true
		}
	}
	if len(unique) == 0 {
		return map[int64]*WindowStats{}, nil
	}
	sort.Slice(unique, func(i, j int) bool { return unique[i] < unique[j] })
	from := timezone.Today()
	key := fmt.Sprintf("%s:%v", from.Format(time.RFC3339), unique)
	done := s.listStats.flight.DoChan(key, func() (any, error) {
		queryCtx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		now := timezone.Now()
		values, err := s.readAccountListStats(queryCtx, unique, from, now)
		if err != nil {
			return nil, err
		}
		result := make(map[int64]*WindowStats, len(unique))
		for _, id := range unique {
			if values[id] == nil {
				return nil, fmt.Errorf("account statistics incomplete")
			}
			result[id] = windowStatsFromAccountStats(values[id])
			result[id].UpdatedAt = &now
		}
		s.attachTodayUpstreamErrors(queryCtx, result, unique)
		s.attachCachedLifetime(result, unique, now)
		return result, nil
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-done:
		if res.Err != nil {
			return nil, res.Err
		}
		stats, ok := res.Val.(map[int64]*WindowStats)
		if !ok {
			return nil, fmt.Errorf("invalid account statistics result")
		}
		return cloneAccountListStats(stats), nil
	}
}

func cloneAccountListStats(stats map[int64]*WindowStats) map[int64]*WindowStats {
	result := make(map[int64]*WindowStats, len(stats))
	for id, value := range stats {
		if value == nil {
			continue
		}
		copy := *value
		copy.LifetimeTokens = cloneStatsPointer(value.LifetimeTokens)
		copy.LifetimeCost = cloneStatsPointer(value.LifetimeCost)
		copy.UpstreamErrors = cloneStatsPointer(value.UpstreamErrors)
		copy.UpdatedAt = cloneStatsPointer(value.UpdatedAt)
		copy.LifetimeUpdatedAt = cloneStatsPointer(value.LifetimeUpdatedAt)
		result[id] = &copy
	}
	return result
}

func cloneStatsPointer[T any](value *T) *T {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func (s *AccountUsageService) readAccountListStats(ctx context.Context, ids []int64, from, until time.Time) (map[int64]*usagestats.AccountStats, error) {
	if reader, ok := s.usageLogRepo.(accountListStatsReader); ok {
		return reader.GetAccountListStatsBatch(ctx, ids, from, until)
	}
	if reader, ok := s.usageLogRepo.(accountWindowStatsBatchReader); ok {
		// 兼容替代仓储；实际 PostgreSQL 实现始终使用上面的双边界只读查询。
		return reader.GetAccountWindowStatsBatch(ctx, ids, from)
	}
	values := make(map[int64]*usagestats.AccountStats, len(ids))
	for _, id := range ids {
		value, err := s.usageLogRepo.GetAccountWindowStats(ctx, id, from)
		if err != nil {
			return nil, err
		}
		values[id] = value
	}
	return values, nil
}

// 累计查询独立限时，每个进程最多一个任务；失败保留旧值，不阻塞今日查询。
func (s *AccountUsageService) attachCachedLifetime(result map[int64]*WindowStats, ids []int64, now time.Time) {
	c := &s.listStats
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lifetime == nil {
		c.lifetime = make(map[int64]accountLifetimeEntry)
	}
	pending := []int64{}
	for _, id := range ids {
		entry := c.lifetime[id]
		ws := result[id]
		ws.LifetimeStatus = "loading"
		if entry.stats != nil {
			attachLifetimeStats(ws, entry.stats)
			asOf := entry.asOf
			ws.LifetimeUpdatedAt = &asOf
			ws.LifetimeStatus = "ready"
			if now.Sub(entry.asOf) >= time.Minute || entry.failed {
				ws.LifetimeStatus = "stale"
			}
		} else if entry.failed {
			ws.LifetimeStatus = "unavailable"
		}
		if !now.Before(entry.retryAt) && (entry.stats == nil || now.Sub(entry.asOf) >= time.Minute) {
			pending = append(pending, id)
		}
	}
	if c.busy || len(pending) == 0 {
		return
	}
	c.busy = true
	go s.loadLifetimeStats(pending)
}

func (s *AccountUsageService) loadLifetimeStats(ids []int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	asOf := timezone.Now()
	values, err := s.readAccountListStats(ctx, ids, time.Time{}, asOf)
	c := &s.listStats
	c.mu.Lock()
	defer c.mu.Unlock()
	c.busy = false
	for _, id := range ids {
		entry := c.lifetime[id]
		entry.failed = err != nil || values[id] == nil
		if !entry.failed {
			value := *values[id]
			entry.stats, entry.asOf = &value, asOf
		}
		entry.retryAt = time.Now().Add(30 * time.Second)
		if _, exists := c.lifetime[id]; !exists && len(c.lifetime) >= 2000 {
			for key := range c.lifetime {
				if !containsStatsAccount(ids, key) {
					delete(c.lifetime, key)
					break
				}
			}
		}
		c.lifetime[id] = entry
	}
}

func containsStatsAccount(ids []int64, id int64) bool {
	for _, candidate := range ids {
		if candidate == id {
			return true
		}
	}
	return false
}
