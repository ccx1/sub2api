package repository

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type rotationTestPool struct {
	nodes    []service.AstraSourceProxyLease
	err      error
	invalid  bool
	requests []service.AstraSourceProxyRequest
}

func (p *rotationTestPool) SelectAstraSourceProxy(ctx context.Context, request service.AstraSourceProxyRequest) (*service.AstraSourceProxyLease, error) {
	p.requests = append(p.requests, request)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if p.err != nil {
		return nil, p.err
	}
	for _, node := range p.nodes {
		if slices.Contains(request.ExcludeIdentities, node.Identity) || slices.Contains(request.ExcludeExitIdentities, node.ExitIdentity) || (node.Proxy != nil && slices.Contains(request.ExcludeProxyIDs, node.Proxy.ID)) {
			continue
		}
		node.SourceAccountID = request.SourceAccountID
		return &node, nil
	}
	return nil, service.ErrAstraProxyExhausted
}
func (p *rotationTestPool) ValidateAstraSourceProxy(ctx context.Context, node *service.AstraSourceProxyLease, borrower int64) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if p.invalid || !time.Now().Before(node.ExpiresAt) {
		return service.ErrAstraProxyLeaseChanged
	}
	return nil
}
func rotationFixture(t *testing.T, limit int, successNode string) (*astraRoutingUpstream, *[]string, *rotationTestPool) {
	t.Helper()
	cfg := &config.Config{}
	cfg.Gateway.CodexGatewayPin = pinConfig()
	cfg.Gateway.CodexGatewayPin.RotateNodes = true
	cfg.Gateway.CodexGatewayPin.IPAffinity = true
	cfg.Gateway.CodexGatewayPin.MaxNodeAttempts = limit
	proxies := &rotationTestPool{}
	for i, name := range []string{"bad", "good", "third"} {
		country := []string{"US", "SG", "JP"}[i]
		proxies.nodes = append(proxies.nodes, service.AstraSourceProxyLease{ID: name, Identity: name, ExitIdentity: name, Name: country + " fixture", Country: country, SourceAccountID: 299, ExpiresAt: time.Now().Add(time.Minute * 4), Proxy: &service.Proxy{ID: int64(i + 1), Protocol: "http", Host: name + ".proxy.test", Port: 8080, Status: "active"}})
	}
	var calls []string
	wrapper := &astraRoutingUpstream{cfg: cfg, proxyResolver: proxies}
	wrapper.delegate = gatewayPinDelegate{call: func(r *http.Request, proxy string, id int64, _ int, _ *tlsfingerprint.Profile) (*http.Response, error) {
		node := strings.TrimSuffix(strings.TrimPrefix(proxy, "http://"), ".proxy.test:8080")
		require.Contains(t, []string{"bad", "good", "third"}, node)
		require.Equal(t, service.HTTPUpstreamProfileOpenAIHarvest, service.HTTPUpstreamProfileFromContext(r.Context()))
		calls = append(calls, fmt.Sprintf("%s:%d", node, id))
		if id == 299 || id == 298 {
			return pinResponse("__oailb=" + node + "; Path=/; Secure; Max-Age=230"), nil
		}
		require.Equal(t, int64(300), id)
		require.Equal(t, "Bearer target-only", r.Header.Get("Authorization"))
		cookie, err := r.Cookie("__oailb")
		require.NoError(t, err)
		require.Equal(t, node, cookie.Value)
		resp := pinResponse("")
		if node != successNode && r.Header.Get("X-Codex-Turn-State") != "" {
			resp.Header.Set("X-Codex-Turn-State", "different-ticket")
		}
		return resp, nil
	}}
	wrapper.SetAstraGatewayPreparer(func(ctx context.Context, id int64) error {
		req := pinRequest(t).WithContext(service.WithAstraSourceAcquisition(ctx))
		resp, err := wrapper.Do(req, "account-proxy", id, 1)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		_, err = io.Copy(io.Discard, resp.Body)
		return err
	})
	return wrapper, &calls, proxies
}
func rotationTarget(t *testing.T) *http.Request {
	r := pinRequest(t)
	r.Header.Set("Authorization", "Bearer target-only")
	return r
}

func TestAstraGatewayRotationRejectsBadNodeAndPinsSuccessfulNode(t *testing.T) {
	s, calls, _ := rotationFixture(t, 3, "good")
	resp, err := s.Do(rotationTarget(t), "target-original", 300, 1)
	require.NoError(t, err)
	consumeAffinityResponse(t, resp, err)
	require.Equal(t, []string{"bad:299", "bad:300", "bad:300", "good:298", "good:300", "good:300", "good:300"}, *calls)
	snapshot := s.AstraGatewaySnapshot(t.Context())
	require.Equal(t, 1, snapshot.ReadyRoutes)
	require.Equal(t, "SG", snapshot.Targets[0].ProxyCountry)
	require.Equal(t, "SG fixture", snapshot.Targets[0].ProxyNode)
	// The same selected proxy reuses qualification without a managed listener.
	resp, err = s.Do(rotationTarget(t), "target-original", 300, 1)
	consumeAffinityResponse(t, resp, err)
	require.Len(t, *calls, 8)
	cookie, proxy, release, err := s.CodexGatewayPinWSRequest(t.Context(), rotationTarget(t).Header, "target-original", 300, 1)
	require.NoError(t, err)
	require.Equal(t, "good", cookie)
	require.Equal(t, "http://good.proxy.test:8080", proxy)
	release()
	require.Len(t, *calls, 8, "WS reuses qualification and the exact selected proxy")
	// Expiration picks the next eligible exit rather than extending old Cookie lifetime.
	pool := s.current(t.Context())
	sourceID := pool.activeSource
	route := pool.routes[sourceID]
	route.expires = time.Now().Add(-time.Second)
	pool.routes[sourceID] = route
	resp, err = s.Do(rotationTarget(t), "target-original", 300, 1)
	consumeAffinityResponse(t, resp, err)
}
func TestAstraGatewayRotationBoundedAndFailsClosed(t *testing.T) {
	s, calls, _ := rotationFixture(t, 2, "never")
	_, err := s.Do(rotationTarget(t), "target-original", 300, 1)
	require.ErrorContains(t, err, "astra_rotation_exhausted")
	require.Equal(t, []string{"bad:299", "bad:300", "bad:300", "good:298", "good:300", "good:300"}, *calls)
	require.Zero(t, s.AstraGatewaySnapshot(t.Context()).ReadyRoutes)
	_, err = s.Do(rotationTarget(t), "target-original", 300, 1)
	require.ErrorContains(t, err, "source_probe_cooldown")
	require.Len(t, *calls, 6)
}
func TestAstraGatewayRotationCancellationAndUnavailablePool(t *testing.T) {
	s, calls, _ := rotationFixture(t, 3, "good")
	s.proxyResolver.(*rotationTestPool).err = service.ErrAstraProxyUnavailable
	_, err := s.Do(rotationTarget(t), "target-original", 300, 1)
	require.ErrorContains(t, err, "astra_rotation_proxy_unavailable")
	require.Empty(t, *calls)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = s.Do(rotationTarget(t).WithContext(ctx), "target-original", 300, 1)
	require.Error(t, err)
	require.Empty(t, *calls)
}
