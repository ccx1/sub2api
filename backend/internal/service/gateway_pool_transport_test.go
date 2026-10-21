//go:build unit

package service

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestPoolTransportRetryPreservesProxyProtection(t *testing.T) {
	for _, mode := range []string{"direct", "fixed", "random_unresolved", "random_proxy", "random_direct", "regional", "default"} {
		t.Run(mode, func(t *testing.T) {
			a := &Account{ID: 1, Platform: PlatformAnthropic, Type: AccountTypeAPIKey,
				Credentials: map[string]any{"pool_mode": true, "pool_mode_retry_status_codes": []any{float64(503)}}}
			cfg := &config.Config{}
			proxyID := int64(2)
			switch mode {
			case "fixed":
				a.ProxyID = &proxyID
			case "random_unresolved", "random_proxy", "random_direct":
				a.Extra = map[string]any{ProxyModeExtraKey: ProxyModeRandom}
				a.randomProxyDirectResolved = mode == "random_direct"
				if mode == "random_proxy" {
					a.Proxy = &Proxy{ID: proxyID}
				}
			case "regional":
				cfg.Gateway.UpstreamRouting.Enabled = true
			case "default":
				delete(a.Credentials, "pool_mode_retry_status_codes")
			}
			repo := &transportTempUnschedRepoStub{}
			svc := &GatewayService{accountRepo: repo, cfg: cfg}
			err := svc.handleUpstreamTransportError(context.Background(), newTransportErrorTestGin(t), a,
				errors.New("dial tcp: connection refused"), OpsUpstreamErrorEvent{})
			var failover *UpstreamFailoverError
			require.ErrorAs(t, err, &failover)
			if mode == "direct" || mode == "random_direct" {
				require.Equal(t, http.StatusServiceUnavailable, failover.StatusCode)
				require.True(t, failover.RetryableOnSameAccount)
				require.True(t, failover.RequestScopedTransient)
				require.Zero(t, repo.calls)
			} else {
				require.Equal(t, http.StatusBadGateway, failover.StatusCode)
				require.Equal(t, 1, repo.calls)
			}
		})
	}
}
