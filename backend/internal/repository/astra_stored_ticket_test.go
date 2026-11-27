package repository

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAstraStoredSourceProxyRestoresOnlyCurrentPoolEgress(t *testing.T) {
	f := newAstraSourceProxyTest(t, 0, ipGuardCandidate(1, "one.example"), ipGuardCandidate(2, "two.example"))
	lease := f.selectProxy(t, service.AstraSourceProxyRequest{})
	egress := fmt.Sprintf("%x", sha256.Sum256([]byte(lease.URL())))
	proxy, err := f.repo.RestoreAstraSourceProxy(t.Context(), f.id, f.id, lease.Proxy.ID, egress)
	require.NoError(t, err)
	require.Equal(t, lease.URL(), proxy.URL())
	_, err = f.repo.RestoreAstraSourceProxy(t.Context(), f.id, f.id, lease.Proxy.ID, "different-egress")
	require.ErrorIs(t, err, service.ErrAstraProxyLeaseChanged)
	f.extra(t, map[string]any{service.RandomProxyPoolScopeExtraKey: "selected", service.RandomProxyPoolIDsExtraKey: []int64{3 - lease.Proxy.ID}})
	_, err = f.repo.RestoreAstraSourceProxy(t.Context(), f.id, f.id, lease.Proxy.ID, egress)
	require.Error(t, err, "removing a proxy from the source pool must revoke reuse")
}

type storedAstraProvider struct {
	service.AstraTicketLifecycle
	prepared, applied, released int
	err                         error
}

func (p *storedAstraProvider) UnifiedAstraTicketsEnabled(context.Context) bool { return true }
func (p *storedAstraProvider) PrepareStoredAstraSources(context.Context) error {
	p.prepared++
	return nil
}
func (p *storedAstraProvider) ApplyStoredAstraTarget(_ context.Context, h http.Header, id int64, protocol string) (string, func(), error) {
	p.applied++
	if p.err != nil {
		return "", func() { p.released++ }, p.err
	}
	h.Set("X-Codex-Turn-State", "stored-state")
	h.Set("Cookie", "__oailb=stored-route; __cflb=stored-lb")
	h.Set("session_id", "stored-session")
	return "stored-proxy", func() { p.released++ }, nil
}

func TestAstraStoredTicketTransportUsesBundleWithoutPreparation(t *testing.T) {
	p := &storedAstraProvider{}
	cfg := &config.Config{}
	cfg.Gateway.CodexGatewayPin = pinConfig()
	upstream := &astraRoutingUpstream{cfg: cfg, tickets: p}
	upstream.delegate = gatewayPinDelegate{call: func(req *http.Request, proxy string, id int64, n int, profile *tlsfingerprint.Profile) (*http.Response, error) {
		require.Equal(t, "Bearer target-token", req.Header.Get("Authorization"))
		require.Equal(t, "stored-proxy", proxy)
		require.Equal(t, "stored-state", req.Header.Get("X-Codex-Turn-State"))
		require.Contains(t, req.Header.Get("Cookie"), "stored-route")
		return pinResponse(""), nil
	}}
	req := pinRequest(t)
	req.Header.Set("Authorization", "Bearer target-token")
	resp, err := upstream.Do(req, "original-proxy", 300, 1)
	require.NoError(t, err)
	require.Zero(t, p.prepared)
	require.Equal(t, 1, p.applied)
	require.Zero(t, p.released)
	require.NoError(t, resp.Body.Close())
	require.Equal(t, 1, p.released)
	require.Empty(t, req.Header.Get("Cookie"), "caller headers remain immutable")
}

func TestAstraStoredTicketTransportFailurePreservesOriginalFallback(t *testing.T) {
	for _, failClosed := range []bool{false, true} {
		t.Run(map[bool]string{false: "fallback", true: "closed"}[failClosed], func(t *testing.T) {
			p := &storedAstraProvider{err: errors.New("no stored bundle")}
			cfg := &config.Config{}
			cfg.Gateway.CodexGatewayPin = pinConfig()
			cfg.Gateway.OpenAICodexTicket.FailClosed = failClosed
			calls := 0
			upstream := &astraRoutingUpstream{cfg: cfg, tickets: p, delegate: gatewayPinDelegate{call: func(req *http.Request, proxy string, _ int64, _ int, _ *tlsfingerprint.Profile) (*http.Response, error) {
				calls++
				require.Equal(t, "original-proxy", proxy)
				return pinResponse(""), nil
			}}}
			resp, err := upstream.Do(pinRequest(t), "original-proxy", 300, 1)
			if failClosed {
				require.Error(t, err)
				require.Zero(t, calls)
			} else {
				require.NoError(t, err)
				require.NoError(t, resp.Body.Close())
				require.Equal(t, 1, calls)
			}
			require.Equal(t, 1, p.released)
		})
	}
}
