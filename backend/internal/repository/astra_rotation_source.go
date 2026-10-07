package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (s *astraRoutingUpstream) prepareRotatedSource(ctx context.Context, pool *codexGatewayPinUpstream) error {
	if s.proxyResolver == nil {
		return service.ErrAstraProxyUnavailable
	}
	for range pool.config.SourceAccountIDs {
		cookie, id := pool.currentCookie("/backend-api/codex/responses", time.Now())
		if cookie == nil {
			break
		}
		pool.mu.Lock()
		route := pool.routes[id]
		pool.mu.Unlock()
		if s.proxyResolver.ValidateAstraSourceProxy(ctx, &route.node, 0) == nil {
			return nil
		}
		pool.discardSourceRoute(id, route)
	}
	if s.preparer == nil {
		return errors.New("source_preparer_unavailable")
	}
	pool.mu.Lock()
	retryAfter := pool.rotationRetryAfter
	pool.mu.Unlock()
	if time.Now().Before(retryAfter) {
		return errors.New("source_probe_cooldown")
	}
	target, _ := ctx.Value(astraRotationTargetKey{}).(int64)
	if pool.rotationCache != nil && pool.rotationCache.sourceSearchPaused(target, time.Now()) {
		return errors.New("astra_rotation_cooling")
	}
	budget, _ := ctx.Value(astraRotationBudgetKey{}).(*astraRotationBudget)
	if budget == nil {
		budget = newAstraRotationBudget(pool)
	}
	s.preparing.Store(true)
	defer s.preparing.Store(false)
	return s.searchRotatedSources(ctx, pool, budget, target)
}

func (s *astraRoutingUpstream) searchRotatedSources(ctx context.Context, pool *codexGatewayPinUpstream, budget *astraRotationBudget, target int64) error {
	lastErr := error(service.ErrAstraProxyExhausted)
	sources := pool.config.SourceAccountIDs
	// 候选查询不发模型请求；每个来源耗尽后不再查询，实际探测严格受总预算限制。
	for scanned := 0; len(sources) > 0 && budget.remaining > 0 && scanned < len(sources)*(astraNodeLimit(pool)+1); scanned++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if s.current(ctx) != pool {
			return errors.New("configuration_changed")
		}
		id := sources[pool.nodeCursor%len(sources)]
		pool.nodeCursor++
		if budget.blockedSources[id] {
			continue
		}
		node, err := s.nextSourceProxy(ctx, pool, budget, id, target)
		if err != nil {
			budget.blockedSources[id] = true
			if !errors.Is(err, service.ErrAstraProxyExhausted) {
				lastErr = err
			}
			pool.recordSourceReason(id, time.Now(), nil, false, err.Error())
			continue
		}
		budget.exclude(*node)
		budget.remaining--
		budget.attempts++
		err = s.probeRotatedSource(ctx, pool, *node, target)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if s.current(ctx) != pool {
			return errors.New("configuration_changed")
		}
		if err == nil {
			pool.mu.Lock()
			pool.rotationRetryAfter = time.Time{}
			pool.mu.Unlock()
			return nil
		}
		if service.AstraProbeFailureNonRetryable(err.Error()) {
			budget.blockedSources[id] = true
			budget.allowOtherSource(*node)
			lastErr = err
		}
		if err.Error() == "astra_rotation_cooling" {
			return err
		}
	}
	if budget.attempts > 0 {
		pool.mu.Lock()
		pool.rotationRetryAfter = time.Now().Add(15 * time.Second)
		pool.mu.Unlock()
	}
	return lastErr
}

func (s *astraRoutingUpstream) nextSourceProxy(ctx context.Context, pool *codexGatewayPinUpstream, budget *astraRotationBudget, source, target int64) (*service.AstraSourceProxyLease, error) {
	excluded := pool.rotationExcludedIdentities(source, target, time.Now())
	for identity := range budget.seen {
		excluded = append(excluded, identity)
	}
	lease, err := s.proxyResolver.SelectAstraSourceProxy(ctx, service.AstraSourceProxyRequest{SourceAccountID: source, ExcludeProxyIDs: budget.proxyIDs, ExcludeExitIdentities: budget.exits, ExcludeIdentities: excluded})
	if err != nil {
		if errors.Is(err, service.ErrAstraProxyExhausted) && len(budget.seen) == 0 && len(excluded) > 0 {
			return nil, errors.New("astra_rotation_cooling")
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, service.ErrAstraProxyExhausted) || errors.Is(err, service.ErrAstraProxySourceUnsupported) {
			return nil, err
		}
		return nil, service.ErrAstraProxyUnavailable
	}
	if lease == nil || lease.SourceAccountID != source || lease.Identity == "" || lease.ID == "" {
		return nil, service.ErrAstraProxyUnavailable
	}
	for _, identity := range excluded {
		if lease.Identity == identity {
			return nil, service.ErrAstraProxyExhausted
		}
	}
	for _, exit := range budget.exits {
		if exit != "" && lease.ExitIdentity == exit {
			return nil, service.ErrAstraProxyExhausted
		}
	}
	return lease, nil
}

func (s *astraRoutingUpstream) probeRotatedSource(ctx context.Context, pool *codexGatewayPinUpstream, node service.AstraSourceProxyLease, target int64) error {
	probeCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	proxy, release, err := s.acquireNode(probeCtx, node, node.SourceAccountID)
	if err != nil {
		return err
	}
	defer release()
	probeCtx = service.WithAstraSourceProxy(probeCtx, node)
	probeCtx = context.WithValue(probeCtx, astraSourceEgressKey{}, astraSourceEgress{node: node, proxy: proxy})
	started := time.Now()
	err = s.preparer(probeCtx, node.SourceAccountID)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if s.current(ctx) != pool {
		return errors.New("configuration_changed")
	}
	pool.mu.Lock()
	status := pool.statuses[node.SourceAccountID]
	pool.mu.Unlock()
	if service.AstraProbeFailureNonRetryable(status.Reason) {
		return errors.New(status.Reason)
	}
	if err != nil && service.AstraProbeFailureNonRetryable(err.Error()) {
		return err
	}
	if cookie, source := pool.currentCookie("/backend-api/codex/responses", time.Now()); cookie != nil {
		pool.mu.Lock()
		route := pool.routes[source]
		pool.mu.Unlock()
		if route.node.SourceAccountID != node.SourceAccountID || route.node.Identity != node.Identity {
			return errors.New("configuration_changed")
		}
		host := astraRoutingHost(cookie.Value)
		pool.rotationCache.observe(node.Identity, host, time.Now())
		if !pool.nodeCooling(node, host, target, time.Now()) {
			return nil
		}
		pool.discardSourceRoute(source, route)
		pool.rotationCache.pauseSourceSearch(target, time.Now())
		return errors.New("astra_rotation_cooling")
	}
	pool.recordSourceReason(node.SourceAccountID, started, nil, false, "source_test_failed")
	pool.rotationCache.rejectSource(node.SourceAccountID, node.Identity, time.Now())
	return errors.New("source_test_failed")
}

func (p *codexGatewayPinUpstream) discardSourceRoute(id int64, expected codexGatewayRoute) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if route, ok := p.routes[id]; ok && route.cookie.Value == expected.cookie.Value && route.node.Identity == expected.node.Identity {
		delete(p.routes, id)
		if p.activeSource == id {
			p.activeSource = 0
		}
	}
}

func (p *codexGatewayPinUpstream) rotationExcludedIdentities(source, target int64, now time.Time) []string {
	if p.rotationCache == nil {
		return nil
	}
	c := p.rotationCache
	c.mu.Lock()
	c.prune(now)
	identities := map[string]bool{}
	for key := range c.blocked {
		if key.kind == "node" || key.kind == "source" {
			identities[key.value] = true
		}
	}
	for identity := range c.hosts {
		identities[identity] = true
	}
	c.mu.Unlock()
	result := []string{}
	for identity := range identities {
		if c.sourceCooling(source, identity, now) || p.nodeCooling(service.AstraSourceProxyLease{Identity: identity}, "", target, now) {
			result = append(result, identity)
		}
	}
	return result
}
