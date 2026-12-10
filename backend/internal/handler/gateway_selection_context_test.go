//go:build unit

package handler

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func withStaleGatewayCompositeRoute(f *gatewaySelectionFixture) {
	f.source.Platform = service.PlatformComposite
	f.c.Request = f.c.Request.WithContext(service.WithCompositeRouteDecision(f.c.Request.Context(), service.CompositeRouteDecision{
		Matched: true, GroupID: f.source.ID, Source: "route", PublicModel: "claude-sonnet-4-5", UpstreamModel: "old-gemini", TargetPlatform: service.PlatformGemini,
	}))
	data, _ := io.ReadAll(f.c.Request.Body)
	f.c.Request.Body = io.NopCloser(strings.NewReader(strings.Replace(string(data), "claude-sonnet-4-5", "old-gemini", 1)))
}

func assertGatewaySelectionSlotsReleased(t *testing.T, f *gatewaySelectionFixture) {
	t.Helper()
	require.Equal(t, f.slots.acquired, f.slots.released)
	require.Equal(t, f.slots.users, f.slots.userReleases)
}

func TestGatewaySelectionContextForwardingHandlers(t *testing.T) {
	for _, endpoint := range gatewaySelectionEndpoints() {
		for _, composite := range []bool{false, true} {
			t.Run(endpoint.name+map[bool]string{false: "/plain", true: "/stale_composite"}[composite], func(t *testing.T) {
				f := newGatewaySelectionFixture(t, endpoint)
				if composite {
					withStaleGatewayCompositeRoute(f)
				}
				endpoint.run(f.h, f.c)
				require.Equal(t, 1, f.upstream.calls, f.response.Body.String())
				require.Equal(t, http.StatusBadRequest, f.response.Code, "fixture upstream's status must be forwarded")
				require.Equal(t, f.fallback.ID, f.upstream.group.ID)
				require.Equal(t, "claude-opus-4-5", gjson.GetBytes(f.upstream.body, "model").String())
				require.Empty(t, f.upstream.target)
				require.Empty(t, f.upstream.mapped)
				current, ok := middleware2.GetAPIKeyFromContext(f.c)
				require.True(t, ok)
				require.Equal(t, f.fallback.ID, *current.GroupID)
				require.Equal(t, f.key.ID, current.ID)
				require.Equal(t, f.key.UserID, current.UserID)
				require.Equal(t, f.source.ID, *f.key.GroupID, "auth snapshot must not be mutated")
				require.False(t, f.key.User.CanBindGroup(f.fallback.ID, true), "administrator-configured fallback remains authorized")
				assertGatewaySelectionSlotsReleased(t, f)
			})
		}
	}
}

func TestGatewaySelectionContextRechecksSourceAndReleasesSlots(t *testing.T) {
	for _, endpoint := range gatewaySelectionEndpoints() {
		for _, scenario := range []struct {
			name   string
			status int
			change func(*gatewaySelectionFixture, *service.APIKey)
		}{
			{"frozen", http.StatusUnauthorized, func(_ *gatewaySelectionFixture, key *service.APIKey) { key.Status = service.StatusAPIKeyDisabled }},
			{"revoked", http.StatusUnauthorized, func(f *gatewaySelectionFixture, _ *service.APIKey) { f.auth.err = service.ErrAPIKeyNotFound }},
			{"wrong_owner", http.StatusUnauthorized, func(_ *gatewaySelectionFixture, key *service.APIKey) { key.UserID++; key.User.ID++ }},
			{"quota_exhausted", http.StatusForbidden, func(_ *gatewaySelectionFixture, key *service.APIKey) { key.Quota = 1; key.QuotaUsed = 1 }},
			{"expired", http.StatusForbidden, func(_ *gatewaySelectionFixture, key *service.APIKey) {
				expired := time.Now().Add(-time.Hour)
				key.ExpiresAt = &expired
			}},
			{"auth_unavailable", http.StatusServiceUnavailable, func(f *gatewaySelectionFixture, _ *service.APIKey) { f.h.apiKeyService = nil }},
		} {
			t.Run(endpoint.name+"/"+scenario.name, func(t *testing.T) {
				f := newGatewaySelectionFixture(t, endpoint)
				latest, user := *f.key, *f.key.User
				latest.User = &user
				f.auth.key = &latest
				scenario.change(f, &latest)
				endpoint.run(f.h, f.c)
				require.Equal(t, scenario.status, f.response.Code, f.response.Body.String())
				require.Zero(t, f.upstream.calls)
				require.NotEmpty(t, f.slots.acquired, "rejection must exercise a selection that already owns an account slot")
				assertGatewaySelectionSlotsReleased(t, f)
			})
		}
	}
}

func TestGatewaySelectionContextTargetModelAndSubscriptionGates(t *testing.T) {
	for _, endpoint := range gatewaySelectionEndpoints() {
		for _, scenario := range []struct {
			name   string
			status int
			change func(*gatewaySelectionFixture)
		}{
			{"model_not_allowed", http.StatusNotFound, func(f *gatewaySelectionFixture) {
				f.fallback.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{"other-model"}}
			}},
			{"user_model_denied", http.StatusNotFound, func(f *gatewaySelectionFixture) {
				rates := &gatewaySelectionDeniedModels{values: map[int64][]string{f.fallback.ID: {"claude-sonnet-4-5"}}}
				f.h.apiKeyService = service.NewAPIKeyService(f.auth, nil, nil, nil, rates, nil, f.h.cfg)
			}},
			{"target_subscription_missing", http.StatusForbidden, func(f *gatewaySelectionFixture) { f.fallback.SubscriptionType = service.SubscriptionTypeSubscription }},
		} {
			t.Run(endpoint.name+"/"+scenario.name, func(t *testing.T) {
				f := newGatewaySelectionFixture(t, endpoint)
				scenario.change(f)
				endpoint.run(f.h, f.c)
				require.Equal(t, scenario.status, f.response.Code, f.response.Body.String())
				require.Zero(t, f.upstream.calls)
				assertGatewaySelectionSlotsReleased(t, f)
			})
		}
	}
}

func TestGatewaySelectionContextUsesTargetPlatformQuota(t *testing.T) {
	for _, endpoint := range gatewaySelectionEndpoints() {
		t.Run(endpoint.name, func(t *testing.T) {
			f := newGatewaySelectionFixture(t, endpoint)
			withStaleGatewayCompositeRoute(f)
			f.h.cfg.RunMode = config.RunModeStandard
			quotas := &gatewaySelectionQuotas{}
			f.h.billingCacheService = service.NewBillingCacheService(nil, &gatewaySelectionUsers{user: f.key.User}, nil, nil, nil, nil, f.h.cfg, quotas)
			t.Cleanup(f.h.billingCacheService.Stop)
			endpoint.run(f.h, f.c)
			require.Equal(t, http.StatusTooManyRequests, f.response.Code, f.response.Body.String())
			require.Equal(t, []string{service.PlatformGemini, service.PlatformAnthropic}, quotas.platforms)
			require.Zero(t, f.upstream.calls)
			assertGatewaySelectionSlotsReleased(t, f)
		})
	}
}

func TestGatewaySelectionContextCountTokensRejectsImplicitFallback(t *testing.T) {
	endpoint := gatewaySelectionEndpoints()[0]
	endpoint.path = "/v1/messages/count_tokens"
	f := newGatewaySelectionFixture(t, endpoint)
	f.h.CountTokens(f.c)
	require.Equal(t, http.StatusNotFound, f.response.Code, f.response.Body.String())
	require.Contains(t, f.response.Body.String(), "does not support group fallback")
	require.Zero(t, f.upstream.calls)
	require.Empty(t, f.slots.acquired)
}
