//go:build unit

package repository

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSchedulerSharedSnapshotIsolatesNestedRuntimeWrites(t *testing.T) {
	cache := newSchedulerCacheUnit(t)
	bucket := service.SchedulerBucket{GroupID: 99, Platform: service.PlatformAnthropic, Mode: service.SchedulerModeSingle}
	expires, factor := time.Now().Add(time.Hour), 1.5
	account := service.Account{ID: 71, Platform: service.PlatformAnthropic, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Schedulable: true, ExpiresAt: &expires, RateMultiplier: &factor,
		GroupIDs: []int64{99}, AccountGroups: []service.AccountGroup{{GroupID: 99, AllowedModels: []string{"allowed"}}},
		Credentials: map[string]any{"model_mapping": map[string]any{"alias": "allowed"}},
		Extra:       map[string]any{"model_rate_limits": map[string]any{"allowed": map[string]any{"reason": "original"}}}}
	token, err := cache.CaptureBucketWriteToken(t.Context(), bucket)
	require.NoError(t, err)
	require.NoError(t, cache.SetSnapshot(t.Context(), bucket, token, []service.Account{account}))
	var workers sync.WaitGroup
	for index := 0; index < 12; index++ {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			for iteration := 0; iteration < 20; iteration++ {
				items, hit, readErr := cache.GetSnapshot(t.Context(), bucket)
				if readErr != nil || !hit || len(items) != 1 {
					t.Errorf("snapshot failed: %v", readErr)
					return
				}
				own := items[0]
				raw := own.Credentials["model_mapping"].(map[string]any)
				if raw["alias"] != "allowed" || own.GroupIDs[0] != 99 || *own.RateMultiplier != factor {
					t.Error("another reader changed the mother copy")
					return
				}
				raw["alias"] = fmt.Sprint(index)
				own.Extra["model_rate_limits"].(map[string]any)["allowed"].(map[string]any)["reason"] = "changed"
				own.AccountGroups[0].AllowedModels[0], own.GroupIDs[0] = "changed", 100
				*own.RateMultiplier = 3
				*own.ExpiresAt = time.Time{}
			}
		}(index)
	}
	workers.Wait()
	items, hit, err := cache.GetSnapshot(t.Context(), bucket)
	require.NoError(t, err)
	require.True(t, hit)
	require.Equal(t, "allowed", items[0].GetMappedModel("alias"))
	require.Equal(t, "original", items[0].Extra["model_rate_limits"].(map[string]any)["allowed"].(map[string]any)["reason"])
	require.Equal(t, "allowed", items[0].AccountGroups[0].AllowedModels[0])
	require.True(t, expires.Equal(*items[0].ExpiresAt))
}
