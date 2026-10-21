package repository

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type waitingAstraProxy struct {
	rotationTestPool
	acquired chan struct{}
	invalid  atomic.Bool
	calls    atomic.Int32
	borrower atomic.Int64
}

func (p *waitingAstraProxy) ValidateAstraSourceProxy(ctx context.Context, node *service.AstraSourceProxyLease, borrower int64) error {
	p.borrower.Store(borrower)
	if p.calls.Add(1) == 1 {
		close(p.acquired)
		return p.rotationTestPool.ValidateAstraSourceProxy(ctx, node, borrower)
	}
	if p.invalid.Load() {
		return service.ErrAstraProxyLeaseChanged
	}
	return p.rotationTestPool.ValidateAstraSourceProxy(ctx, node, borrower)
}

func TestAstraTargetWaitRejectsInvalidProxyBeforeSending(t *testing.T) {
	s := concurrentAstraWrapper()
	s.cfg.Gateway.CodexGatewayPin.RotateNodes = true
	s.cfg.Gateway.CodexGatewayPin.IPAffinity = true
	seedConcurrentAstraRoute(t, s, "old")
	pool := s.current(t.Context())
	pool.mu.Lock()
	route := pool.routes[299]
	route.node = service.AstraSourceProxyLease{ID: "node", Identity: "node", SourceAccountID: 299, ExpiresAt: time.Now().Add(time.Hour)}
	pool.routes[299] = route
	pool.mu.Unlock()
	resolver := &waitingAstraProxy{acquired: make(chan struct{})}
	s.proxyResolver = resolver
	pool.targetProbeMu.Lock()
	var sent atomic.Int32
	s.delegate = gatewayPinDelegate{call: func(*http.Request, string, int64, int, *tlsfingerprint.Profile) (*http.Response, error) {
		sent.Add(1)
		return pinResponse(""), nil
	}}
	results := make(chan error, 1)
	go func() {
		_, _, _, release, err := s.targetRouteOnce(pinRequest(t), "", 300, 1, nil)
		release()
		results <- err
	}()
	<-resolver.acquired
	resolver.invalid.Store(true)
	pool.targetProbeMu.Unlock()
	require.ErrorIs(t, receiveAstraAdmission(t, results), service.ErrAstraProxyLeaseChanged)
	require.Equal(t, int64(300), resolver.borrower.Load())
	require.Equal(t, int32(2), resolver.calls.Load(), "获得锁后必须重新校验租约")
	require.Zero(t, sent.Load(), "排队期间失效的代理不能接收目标凭据")
}
