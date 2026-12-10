//go:build unit

package repository

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestDeepseekCacheLuaQuotaAndOwnerIsolation(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	a := NewGatewayCache(client).(service.DeepseekFileUploadStore)
	b := NewGatewayCache(client).(service.DeepseekFileUploadStore)
	ctx := context.Background()
	file := service.DeepseekFile{ID: "old", AccountID: 5, Origin: "https://deepseek-test.invalid", Bytes: 4, CreatedAt: time.Now()}
	require.NoError(t, a.SaveDeepseekFile(ctx, 7, file))
	var pending sync.WaitGroup
	results := make(chan string, 10)
	errors := make(chan error, 10)
	for i := range 10 {
		pending.Add(1)
		go func(i int) {
			defer pending.Done()
			store := a
			if i%2 == 1 {
				store = b
			}
			token, err := store.ReserveDeepseekFileUpload(ctx, 7, 3, 3, 10)
			if err != nil {
				errors <- err
			} else {
				results <- token
			}
		}(i)
	}
	pending.Wait()
	close(results)
	close(errors)
	var tokens []string
	for token := range results {
		tokens = append(tokens, token)
	}
	require.Len(t, tokens, 2)
	for err := range errors {
		require.ErrorIs(t, err, service.ErrDeepseekFileQuota)
	}
	require.NoError(t, a.ReleaseDeepseekFileUpload(ctx, 7, tokens[0]))
	replacement, err := b.ReserveDeepseekFileUpload(ctx, 7, 3, 3, 10)
	require.NoError(t, err)
	file.ID, file.Bytes = "new", 3
	require.Error(t, a.CommitDeepseekFileUpload(ctx, 8, file, replacement))
	require.NoError(t, a.CommitDeepseekFileUpload(ctx, 7, file, replacement))
	owned, err := b.LookupDeepseekFiles(ctx, 8, []string{"new"})
	require.NoError(t, err)
	require.Empty(t, owned)
	owned, err = b.LookupDeepseekFiles(ctx, 7, []string{"new"})
	require.NoError(t, err)
	require.Equal(t, int64(5), owned["new"].AccountID)
	require.Error(t, b.DeleteDeepseekFile(ctx, 7, 6, "new"))
	require.NoError(t, b.DeleteDeepseekFile(ctx, 7, 5, "new"))
	_, err = a.ReserveDeepseekFileUpload(ctx, 7, 3, 3, 10)
	require.NoError(t, err, "confirmed delete frees its count and bytes")
}
