package repository

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

type astraSourceEgress struct {
	node  service.AstraSourceProxyLease
	proxy string
}
type astraSourceEgressKey struct{}
type astraRotationBudgetKey struct{}
type astraRotationTargetKey struct{}
type astraRotationBudget struct {
	remaining      int
	attempts       int
	seen           map[string]bool
	proxyIDs       []int64
	exits          []string
	blockedSources map[int64]bool
}

func astraNodeLimit(pool *codexGatewayPinUpstream) int {
	if pool.config.MaxNodeAttempts > 0 {
		return pool.config.MaxNodeAttempts
	}
	return 3
}
func newAstraRotationBudget(pool *codexGatewayPinUpstream) *astraRotationBudget {
	return &astraRotationBudget{remaining: astraNodeLimit(pool), seen: map[string]bool{}, blockedSources: map[int64]bool{}}
}
func (b *astraRotationBudget) exclude(node service.AstraSourceProxyLease) {
	if b.seen[node.Identity] {
		return
	}
	b.seen[node.Identity] = true
	if node.Proxy != nil {
		b.proxyIDs = append(b.proxyIDs, node.Proxy.ID)
	}
	if node.ExitIdentity != "" {
		b.exits = append(b.exits, node.ExitIdentity)
	}
}

func (b *astraRotationBudget) allowOtherSource(node service.AstraSourceProxyLease) {
	delete(b.seen, node.Identity)
	if node.Proxy != nil {
		b.proxyIDs = slices.DeleteFunc(append([]int64(nil), b.proxyIDs...), func(id int64) bool { return id == node.Proxy.ID })
	}
	b.exits = slices.DeleteFunc(append([]string(nil), b.exits...), func(exit string) bool { return exit == node.ExitIdentity })
}
func (s *astraRoutingUpstream) SetAstraSourceProxyResolver(resolver service.AstraSourceProxyResolver) {
	s.prepareMu.Lock()
	defer s.prepareMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.proxyResolver = resolver
	if s.pool != nil {
		s.pool.proxyResolver = resolver
	}
}
func (s *astraRoutingUpstream) acquireNode(ctx context.Context, node service.AstraSourceProxyLease, accountID int64) (string, func(), error) {
	if s.proxyResolver == nil {
		return "", func() {}, service.ErrAstraProxyUnavailable
	}
	if err := s.proxyResolver.ValidateAstraSourceProxy(ctx, &node, accountID); err != nil {
		return "", func() {}, err
	}
	return node.URL(), func() {}, nil
}

func (s *astraRoutingUpstream) targetRoute(req *http.Request, proxy string, id int64, n int, profile *tlsfingerprint.Profile) (*http.Cookie, [32]byte, string, func(), error) {
	pool := s.current(req.Context())
	if pool == nil || !pool.config.RotateNodes {
		return s.targetRouteOnce(req, proxy, id, n, profile)
	}
	ctx, cancel := context.WithTimeout(req.Context(), 180*time.Second)
	defer cancel()
	budget := newAstraRotationBudget(pool)
	if _, source := pool.currentCookie(req.URL.Path, time.Now()); source != 0 {
		pool.mu.Lock()
		node := pool.routes[source].node
		pool.mu.Unlock()
		budget.exclude(node)
		budget.remaining--
	}
	req = req.Clone(context.WithValue(context.WithValue(ctx, astraRotationTargetKey{}, id), astraRotationBudgetKey{}, budget))
	for {
		priorCookie, priorSource := pool.currentCookie(req.URL.Path, time.Now())
		cookie, key, egress, release, err := s.targetRouteOnce(req, proxy, id, n, profile)
		if err == nil {
			return cookie, key, egress, release, nil
		}
		if ctx.Err() != nil {
			return nil, key, proxy, func() {}, ctx.Err()
		}
		if s.current(ctx) != pool {
			return nil, key, proxy, func() {}, errors.New("configuration_changed")
		}
		if err.Error() == "astra_rotation_cooling" && priorCookie == nil {
			return nil, key, proxy, func() {}, err
		}
		switch err.Error() {
		case "astra_rotation_node_unavailable":
			pool.mu.Lock()
			if route, ok := pool.routes[priorSource]; ok && priorCookie != nil && route.cookie.Value == priorCookie.Value {
				delete(pool.routes, priorSource)
				pool.activeSource = 0
			}
			pool.mu.Unlock()
		case "astra_rotation_cooling", "target_probe_degraded", "target_route_changed", "target_probe_failed":
			pool.targetMu.Lock()
			check := pool.targetChecks[id]
			pool.mu.Lock()
			if route, ok := pool.routes[check.sourceID]; ok && sha256.Sum256([]byte(route.cookie.Value)) == check.cookieFingerprint && route.node.Identity == check.node.Identity {
				delete(pool.routes, check.sourceID)
				status := pool.statuses[check.sourceID]
				status.State = "candidate"
				status.Reason = "source_passed_target_failed"
				pool.statuses[check.sourceID] = status
				pool.activeSource = 0
			}
			pool.mu.Unlock()
			pool.targetMu.Unlock()
		default:
			return nil, key, proxy, func() {}, err
		}
		if budget.remaining <= 0 {
			pool.mu.Lock()
			pool.rotationRetryAfter = time.Now().Add(15 * time.Second)
			pool.mu.Unlock()
			return nil, key, proxy, func() {}, errors.New("astra_rotation_exhausted")
		}
	}
}

// A reused listener must open a new CONNECT, never reuse a previous node's idle connection.
func astraFreshRequest(r *http.Request) *http.Request {
	return r.Clone(service.WithHTTPUpstreamProfile(r.Context(), service.HTTPUpstreamProfileOpenAIHarvest))
}

type astraLeaseBody struct {
	io.ReadCloser
	release func()
	once    sync.Once
}

func (b *astraLeaseBody) Close() error { err := b.ReadCloser.Close(); b.once.Do(b.release); return err }
func attachAstraLease(resp *http.Response, err error, release func()) (*http.Response, error) {
	if err != nil || resp == nil || resp.Body == nil {
		release()
		return resp, err
	}
	resp.Body = &astraLeaseBody{ReadCloser: resp.Body, release: release}
	return resp, err
}
