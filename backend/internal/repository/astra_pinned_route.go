package repository

import (
	"context"
	"crypto/sha256"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 续接只能验证最初使用的路由，不能换出口后继续旧响应会话。
func (s *astraRoutingUpstream) ValidateAstraGatewayPinnedRoute(ctx context.Context, pinned service.AstraPinnedRoute) error {
	pool := s.current(ctx)
	if service.AstraBorrowingRequiredFromContext(ctx) && (pool == nil || !pool.config.RotateNodes || !containsTarget(pool.config.TargetAccountIDs, pinned.AccountID)) {
		return service.ErrAstraProxyLeaseChanged
	}
	if pool == nil || !containsTarget(pool.config.TargetAccountIDs, pinned.AccountID) {
		return service.ErrAstraProxyLeaseChanged
	}
	pool.targetMu.Lock()
	check, checked := pool.targetChecks[pinned.AccountID]
	pool.targetMu.Unlock()
	pool.mu.Lock()
	route, exists := pool.routes[check.sourceID]
	pool.mu.Unlock()
	if !checked || !exists || !check.passed || !time.Now().Before(check.expires) || !time.Now().Before(route.expires) || route.cookie.Value != pinned.Cookie || route.proxy != pinned.ProxyURL || check.cookieFingerprint != sha256.Sum256([]byte(pinned.Cookie)) || check.node.Identity != route.node.Identity {
		return service.ErrAstraProxyLeaseChanged
	}
	if err := pool.validateDonor(ctx, check.sourceID); err != nil {
		return err
	}
	if pool.config.RotateNodes && (s.proxyResolver == nil || s.proxyResolver.ValidateAstraSourceProxy(ctx, &route.node, pinned.AccountID) != nil) {
		return service.ErrAstraProxyLeaseChanged
	}
	return nil
}
