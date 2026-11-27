//go:build unit

package repository

import (
	"context"
	"fmt"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func BenchmarkSchedulerSnapshotDecodedMemo(b *testing.B) {
	for _, warm := range []bool{false, true} {
		b.Run(fmt.Sprintf("warm=%v", warm), func(b *testing.B) {
			mr := miniredis.RunT(b)
			rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
			defer rdb.Close()
			cache := newSchedulerCacheWithChunkSizes(rdb, 128, 256).(*schedulerCache)
			ctx := context.Background()
			bucket := service.SchedulerBucket{GroupID: 1, Platform: service.PlatformOpenAI, Mode: service.SchedulerModeSingle}
			accounts := make([]service.Account, 100)
			for index := range accounts {
				accounts[index] = service.Account{ID: int64(index + 1), Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Credentials: map[string]any{"model_mapping": map[string]any{"alias": "upstream"}}, Extra: map[string]any{"quota_limit": 100.0}}
			}
			token, err := cache.CaptureBucketWriteToken(ctx, bucket)
			if err != nil {
				b.Fatal(err)
			}
			if err := cache.SetSnapshot(ctx, bucket, token, accounts); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if !warm {
					cache.dropSnapshotEntry(bucket.String())
				}
				result, hit, err := cache.GetSnapshot(ctx, bucket)
				if err != nil || !hit || len(result) != 100 {
					b.Fatalf("unexpected snapshot: hit=%v err=%v", hit, err)
				}
			}
		})
	}
}
