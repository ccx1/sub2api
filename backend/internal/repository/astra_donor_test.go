package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type exclusiveDonorResolver struct {
	*rotationTestPool
	blocked  bool
	identity string
}

func (p *exclusiveDonorResolver) AstraDonorIdentity(ctx context.Context, id int64) (string, error) {
	return p.identity, p.ValidateAstraDonor(ctx, id)
}

func (p *exclusiveDonorResolver) ValidateAstraDonor(context.Context, int64) error {
	if p.blocked {
		return service.ErrAstraDonorUnavailable
	}
	return nil
}

func TestAstraExclusiveDonorRevocationFencesHTTPAndWSCache(t *testing.T) {
	s, calls, proxies := rotationFixture(t, 3, "good")
	resolver := &exclusiveDonorResolver{rotationTestPool: proxies}
	s.SetAstraSourceProxyResolver(resolver)
	resp, err := s.Do(rotationTarget(t), "target-original", 300, 1)
	consumeAffinityResponse(t, resp, err)
	pool := s.current(t.Context())
	pool.mu.Lock()
	route := pool.routes[pool.activeSource]
	pool.mu.Unlock()
	require.NotEmpty(t, route.cookie.Value)
	before := len(*calls)
	resolver.blocked = true
	err = s.ValidateAstraGatewayPinnedRoute(t.Context(), service.AstraPinnedRoute{AccountID: 300, Cookie: route.cookie.Value, ProxyURL: route.proxy})
	require.ErrorIs(t, err, service.ErrAstraDonorUnavailable)
	_, err = s.Do(rotationTarget(t), "target-original", 300, 1)
	require.Error(t, err)
	require.Len(t, *calls, before, "撤销后不得为目标或来源发新请求")
	require.Empty(t, pool.routes)
	require.Empty(t, pool.targetChecks)
}

func TestAstraExclusiveDonorLateSourceCannotRestoreRoute(t *testing.T) {
	s, _, proxies := rotationFixture(t, 3, "good")
	resolver := &exclusiveDonorResolver{rotationTestPool: proxies, blocked: true}
	s.SetAstraSourceProxyResolver(resolver)
	pool := s.current(t.Context())
	pool.recordValidatedSource(t.Context(), 299, time.Now(), &codexGatewayRoute{expires: time.Now().Add(time.Minute)}, true)
	require.Empty(t, pool.routes)
}

func TestAstraExclusiveDonorNewGrantCannotReuseOldRoute(t *testing.T) {
	s, calls, proxies := rotationFixture(t, 3, "good")
	resolver := &exclusiveDonorResolver{rotationTestPool: proxies, identity: "grant1:admission1"}
	s.SetAstraSourceProxyResolver(resolver)
	resp, err := s.Do(rotationTarget(t), "target-original", 300, 1)
	consumeAffinityResponse(t, resp, err)
	pool := s.current(t.Context())
	pool.mu.Lock()
	sourceID := pool.activeSource
	old := pool.routes[sourceID]
	pool.mu.Unlock()
	before := len(*calls)
	resolver.identity = "grant2:admission1"
	_, _, release, err := s.CodexGatewayPinWSRequest(t.Context(), rotationTarget(t).Header, "target-original", 300, 1)
	release()
	require.ErrorIs(t, err, service.ErrAstraDonorUnavailable)
	require.Len(t, *calls, before)
	pool.recordValidatedSource(t.Context(), sourceID, time.Now(), &old, true)
	require.Empty(t, pool.routes, "旧权益采集晚到不能恢复新权益借票资格")
	resolver.identity = "grant2:admission2"
	pool.recordValidatedSource(t.Context(), sourceID, time.Now(), &old, true)
	require.Empty(t, pool.routes, "复检退组后新一轮入选不能复用旧来源")
}

func TestAstraExclusiveDonorSnapshotDropsInvalidReadyCapacity(t *testing.T) {
	s, calls, proxies := rotationFixture(t, 3, "good")
	resolver := &exclusiveDonorResolver{rotationTestPool: proxies}
	s.SetAstraSourceProxyResolver(resolver)
	resp, err := s.Do(rotationTarget(t), "target-original", 300, 1)
	consumeAffinityResponse(t, resp, err)
	require.Equal(t, 1, s.AstraGatewaySnapshot(t.Context()).ReadyRoutes)
	before := len(*calls)
	resolver.blocked = true
	require.Zero(t, s.AstraGatewaySnapshot(t.Context()).ReadyRoutes)
	require.Len(t, *calls, before, "状态刷新只核验资格，不触发模型请求")
}
