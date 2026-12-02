//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type concurrencySnapshotCache struct {
	stubConcurrencyCacheForTest
	read func(context.Context, []int64) (map[int64]int, error)
}

func (c *concurrencySnapshotCache) GetAccountConcurrencyBatch(ctx context.Context, ids []int64) (map[int64]int, error) {
	return c.read(ctx, ids)
}

func TestAccountConcurrencySnapshotCompleteAndBounded(t *testing.T) {
	ids := make([]int64, 501)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	var sizes []int
	cache := &concurrencySnapshotCache{read: func(_ context.Context, batch []int64) (map[int64]int, error) {
		sizes = append(sizes, len(batch))
		out := make(map[int64]int, len(batch))
		for _, id := range batch {
			out[id] = int(id % 3)
		}
		return out, nil
	}}
	counts, err := NewConcurrencyService(cache).GetAccountConcurrencySnapshot(context.Background(), ids)
	require.NoError(t, err)
	require.Equal(t, []int{250, 250, 1}, sizes)
	require.Len(t, counts, len(ids))
	require.Equal(t, 0, counts[3])
	require.Equal(t, 2, counts[2])
}

func TestAccountConcurrencySnapshotRejectsUnknownAndPartial(t *testing.T) {
	for name, read := range map[string]func(context.Context, []int64) (map[int64]int, error){
		"error": func(context.Context, []int64) (map[int64]int, error) {
			return map[int64]int{1: 0}, errors.New("cache unavailable")
		},
		"missing":  func(context.Context, []int64) (map[int64]int, error) { return map[int64]int{1: 0}, nil },
		"nil":      func(context.Context, []int64) (map[int64]int, error) { return nil, nil },
		"negative": func(context.Context, []int64) (map[int64]int, error) { return map[int64]int{1: 0, 2: -1}, nil },
	} {
		t.Run(name, func(t *testing.T) {
			counts, err := NewConcurrencyService(&concurrencySnapshotCache{read: read}).GetAccountConcurrencySnapshot(context.Background(), []int64{1, 2})
			require.Error(t, err)
			require.Nil(t, counts)
		})
	}
	for _, svc := range []*ConcurrencyService{nil, NewConcurrencyService(nil)} {
		counts, err := svc.GetAccountConcurrencySnapshot(context.Background(), []int64{1})
		require.Error(t, err)
		require.Nil(t, counts)
		counts, err = svc.GetAccountConcurrencySnapshot(context.Background(), nil)
		require.NoError(t, err)
		require.Empty(t, counts)
	}
}

func TestAccountConcurrencySnapshotDeadlineDiscardsEarlierBatches(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	cache := &concurrencySnapshotCache{read: func(_ context.Context, ids []int64) (map[int64]int, error) {
		calls++
		out := make(map[int64]int, len(ids))
		for _, id := range ids {
			out[id] = 0
		}
		cancel()
		return out, nil
	}}
	counts, err := NewConcurrencyService(cache).GetAccountConcurrencySnapshot(ctx, make([]int64, 251))
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, counts)
	require.Equal(t, 1, calls)
}
