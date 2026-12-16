package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/pkg/poolguard"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func admissionFixture(t *testing.T) *accountPoolErrorGuard {
	t.Helper()
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	g := newAccountPoolErrorGuard(db, client, "admission-fixture", nil)
	g.slots = make(chan struct{}, 1)
	g.cache[7] = poolGuardCacheEntry{
		account: poolGuardAccount{version: "old", policy: poolguard.Policy{Enabled: true, WindowMinutes: 5, MinSamples: 20, Threshold: 95}},
		expires: time.Now().Add(time.Hour),
	}
	return g
}

func admissionSnapshot(t *testing.T, g *accountPoolErrorGuard, version string) poolguard.Evidence {
	t.Helper()
	e, err := g.store.Snapshot(context.Background(), 7, version, 5)
	require.NoError(t, err)
	return e
}

func TestPoolGuardOpenAttemptAndCallerCancellation(t *testing.T) {
	g := admissionFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := g.begin(ctx, 7)
	require.NotNil(t, done)
	require.False(t, admissionSnapshot(t, g, "old").Ready)
	cancel()
	require.Eventually(t, func() bool { return admissionSnapshot(t, g, "old").Ready }, time.Second, time.Millisecond)
	done(poolguard.Outcome{Known: true, Failed: true})
	require.Zero(t, admissionSnapshot(t, g, "old").Total)
}

func TestPoolGuardMissingObservationProtectsOnlyKnownGeneration(t *testing.T) {
	for _, tt := range []struct {
		name     string
		saturate bool
		out      poolguard.Outcome
	}{
		{"completion_saturation", true, poolguard.Outcome{Known: true}},
		{"unsupported_body", false, poolguard.Outcome{Incomplete: true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := admissionFixture(t)
			done := g.begin(context.Background(), 7)
			require.NotNil(t, done)
			if tt.saturate {
				g.slots <- struct{}{}
			}
			done(tt.out)
			require.False(t, admissionSnapshot(t, g, "old").Ready)
			require.True(t, admissionSnapshot(t, g, "new").Ready)
		})
	}
}

type poolGuardFailPublicationEnd struct {
	redis.UniversalClient
	failing bool
}

func (r *poolGuardFailPublicationEnd) ZRem(ctx context.Context, key string, members ...interface{}) *redis.IntCmd {
	if r.failing {
		return redis.NewIntResult(0, context.DeadlineExceeded)
	}
	return r.UniversalClient.ZRem(ctx, key, members...)
}

func TestPoolGuardPublisherRetriesItsOriginalFence(t *testing.T) {
	g := admissionFixture(t)
	fault := &poolGuardFailPublicationEnd{UniversalClient: g.store.Redis, failing: true}
	g.store.Redis = fault
	require.False(t, g.gap(7, "old"))
	require.False(t, admissionSnapshot(t, g, "new").Ready)
	fault.failing = false
	require.True(t, g.flushGaps(context.Background()))
	require.True(t, admissionSnapshot(t, g, "new").Ready)
	require.False(t, admissionSnapshot(t, g, "old").Ready)
}

func TestPoolGuardAdmissionBeforeLoadSlotRejection(t *testing.T) {
	g := admissionFixture(t)
	g.slots <- struct{}{}
	ctx := context.Background()
	done := g.begin(ctx, 7)
	require.NotNil(t, done)
	keys, err := g.store.Redis.Keys(ctx, "*:pending").Result()
	require.NoError(t, err)
	require.Len(t, keys, 1)
	require.EqualValues(t, 1, g.store.Redis.ZCard(ctx, keys[0]).Val())
	done(poolguard.Outcome{Known: true})
	require.Zero(t, g.store.Redis.ZCard(ctx, keys[0]).Val())
	require.False(t, admissionSnapshot(t, g, "new").Ready)
}
