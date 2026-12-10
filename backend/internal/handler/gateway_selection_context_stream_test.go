//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type gatewaySelectionPingSlots struct {
	*gatewaySelectionSlots
	readyAt time.Time
}

func (s *gatewaySelectionPingSlots) AcquireUserSlot(ctx context.Context, id int64, limit int, requestID string) (bool, error) {
	if time.Now().Before(s.readyAt) {
		return false, nil
	}
	return s.gatewaySelectionSlots.AcquireUserSlot(ctx, id, limit, requestID)
}

type gatewaySelectionStreamInflight struct {
	*handlerInflightCache
	reserves, releases atomic.Int64
}

func (c *gatewaySelectionStreamInflight) ReserveInflightBalance(ctx context.Context, userID int64, requestID string, amount, balance float64, ttl time.Duration) (bool, float64, error) {
	c.reserves.Add(1)
	return c.handlerInflightCache.ReserveInflightBalance(ctx, userID, requestID, amount, balance, ttl)
}

func (c *gatewaySelectionStreamInflight) ReleaseInflightBalance(ctx context.Context, userID int64, requestID string) error {
	c.releases.Add(1)
	return c.handlerInflightCache.ReleaseInflightBalance(ctx, userID, requestID)
}

func TestGatewaySelectionContextRejectsAfterQueueHeartbeatWithSSE(t *testing.T) {
	for _, endpoint := range gatewaySelectionEndpoints()[1:] {
		for _, failure := range []string{"user_model_denied", "subscription_missing"} {
			t.Run(endpoint.name+"/"+failure, func(t *testing.T) {
				streaming := endpoint
				streaming.body = strings.Replace(endpoint.body, `"model":`, `"stream":true,"model":`, 1)
				f := newGatewaySelectionFixture(t, streaming)
				f.source.RateMultiplier, f.fallback.RateMultiplier = 1, 1
				f.h.cfg.RunMode = config.RunModeStandard
				f.h.cfg.Billing.InflightReservation = config.InflightReservationConfig{Enabled: true, TTLSeconds: 60, DefaultMaxTokens: 100}
				cache := &gatewaySelectionStreamInflight{handlerInflightCache: newHandlerInflightCache(100)}
				f.h.billingCacheService = service.NewBillingCacheService(cache, nil, nil, nil, nil, nil, f.h.cfg, nil)
				t.Cleanup(f.h.billingCacheService.Stop)
				waiting := &gatewaySelectionPingSlots{gatewaySelectionSlots: f.slots, readyAt: time.Now().Add(20 * time.Millisecond)}
				f.h.concurrencyHelper = NewConcurrencyHelper(service.NewConcurrencyService(waiting), SSEPingFormatComment, time.Millisecond)
				if failure == "user_model_denied" {
					rates := &gatewaySelectionDeniedModels{values: map[int64][]string{f.fallback.ID: {"claude-sonnet-4-5"}}}
					f.h.apiKeyService = service.NewAPIKeyService(f.auth, nil, nil, nil, rates, nil, f.h.cfg)
				} else {
					f.fallback.SubscriptionType = service.SubscriptionTypeSubscription
				}
				streaming.run(f.h, f.c)
				require.Equal(t, http.StatusOK, f.response.Code, f.response.Body.String())
				require.Contains(t, f.response.Header().Get("Content-Type"), "text/event-stream")
				output := f.response.Body.String()
				require.Contains(t, output, string(SSEPingFormatComment), "real user-slot waiting must have committed the stream")
				for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
					switch {
					case line == "", strings.HasPrefix(line, ":"), strings.HasPrefix(line, "event:"):
					case strings.HasPrefix(line, "data: "):
						require.True(t, json.Valid([]byte(strings.TrimPrefix(line, "data: "))), line)
					default:
						t.Fatalf("bare response data after SSE heartbeat: %s", line)
					}
				}
				if endpoint.name == "responses" {
					require.Contains(t, output, "event: response.failed\n")
					response, _ := parseResponsesFailedSSE(t, output[strings.Index(output, "event: response.failed\n"):])
					require.Equal(t, "failed", response["status"])
				} else {
					require.Contains(t, output, "event: error\ndata: ")
				}
				require.Zero(t, f.upstream.calls)
				assertGatewaySelectionSlotsReleased(t, f)
				require.EqualValues(t, 1, cache.reserves.Load(), "the source request must hold a real reservation")
				require.EqualValues(t, 1, cache.releases.Load())
				require.Zero(t, cache.count(), "rejection must return the handler's reservation")
			})
		}
	}
}
