package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestCyberTranscriptIndexRoundTripExpiresAndKeepsScopesSeparate(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	cache := &gatewayCache{rdb: client}
	ctx := context.Background()
	require.NoError(t, cache.SetIndexedCyberSessionBlocked(ctx, service.CyberSessionBlock{APIKeyID: 7, ScopeKey: "one", Keys: []string{"exact"}, TranscriptLengths: []int{3, 2}}, time.Minute))
	lengths, err := cache.CyberSessionTranscriptLengths(ctx, 7, "one")
	require.NoError(t, err)
	require.ElementsMatch(t, []int{2, 3}, lengths)
	lengths, err = cache.CyberSessionTranscriptLengths(ctx, 8, "one")
	require.NoError(t, err)
	require.Empty(t, lengths)
	lengths, err = cache.CyberSessionTranscriptLengths(ctx, 7, "two")
	require.NoError(t, err)
	require.Empty(t, lengths)
	server.FastForward(2 * time.Minute)
	lengths, err = cache.CyberSessionTranscriptLengths(ctx, 7, "one")
	require.NoError(t, err)
	require.Empty(t, lengths)
}
