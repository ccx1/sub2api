package admin

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type userDisplayMetric struct {
	Value     *int       `json:"value"`
	SampledAt *time.Time `json:"sampled_at"`
	Stale     bool       `json:"stale"`
}
type userDisplaySnapshot struct {
	Concurrency userDisplayMetric `json:"concurrency"`
	RPM         userDisplayMetric `json:"rpm"`
	Refreshing  bool              `json:"refreshing"`
}

var userDisplayCache = struct {
	sync.Mutex
	entries map[int64]userDisplaySnapshot
}{entries: map[int64]userDisplaySnapshot{}}

func (h *UserHandler) GetLiveUsage(c *gin.Context) {
	if adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		response.Error(c, http.StatusForbidden, "User live metrics are not available for restricted access")
		return
	}
	ids, err := parseUserDisplayIDs(c.Query("user_ids"))
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	var rpm map[int64]int
	var loads map[int64]*service.UserLoadInfo
	var rpmErr, loadErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		query, stop := context.WithTimeout(ctx, 2*time.Second)
		defer stop()
		reader, ok := h.adminService.(interface {
			GetUserRPMBatchForDisplay(context.Context, []int64) (map[int64]int, error)
		})
		if !ok {
			rpmErr = errors.New("unavailable")
			return
		}
		rpm, rpmErr = reader.GetUserRPMBatchForDisplay(query, ids)
		if query.Err() != nil {
			rpmErr = query.Err()
		}
	}()
	go func() {
		defer wg.Done()
		if h.concurrencyService == nil {
			loadErr = errors.New("unavailable")
			return
		}
		query, stop := context.WithTimeout(ctx, 2*time.Second)
		defer stop()
		users := make([]service.UserWithConcurrency, len(ids))
		for i, id := range ids {
			users[i] = service.UserWithConcurrency{ID: id}
		}
		loads, loadErr = h.concurrencyService.GetUsersLoadBatch(query, users)
		if query.Err() != nil {
			loadErr = query.Err()
		}
	}()
	wg.Wait()
	now := time.Now().UTC()
	result := map[int64]userDisplaySnapshot{}
	userDisplayCache.Lock()
	defer userDisplayCache.Unlock()
	for _, id := range ids {
		item := userDisplayCache.entries[id]
		item.RPM.Stale = true
		item.Concurrency.Stale = true
		if rpmErr == nil {
			if value, ok := rpm[id]; ok {
				v := value
				item.RPM = userDisplayMetric{Value: &v, SampledAt: &now}
			}
		}
		if loadErr == nil {
			if value := loads[id]; value != nil {
				v := value.CurrentConcurrency
				item.Concurrency = userDisplayMetric{Value: &v, SampledAt: &now}
			}
		}
		item.Refreshing = false
		result[id] = item
		userDisplayCache.entries[id] = item
	}
	if len(userDisplayCache.entries) > 2000 {
		for id := range userDisplayCache.entries {
			if _, current := result[id]; !current {
				delete(userDisplayCache.entries, id)
			}
		}
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, gin.H{"snapshots": result})
}

func parseUserDisplayIDs(raw string) ([]int64, error) {
	parts := strings.Split(raw, ",")
	if len(parts) == 0 || len(parts) > 100 {
		return nil, errors.New("select 1 to 100 user IDs")
	}
	seen := map[int64]bool{}
	ids := []int64{}
	for _, part := range parts {
		id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil || id <= 0 || seen[id] {
			return nil, errors.New("user IDs must be positive and unique")
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids, nil
}
