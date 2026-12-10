//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type modelNegativeCacheRelayRepo struct {
	gatewayModelsAccountRepoStub
	modelWrites int
}

func (r *modelNegativeCacheRelayRepo) SetModelRateLimit(context.Context, int64, string, time.Time, ...string) error {
	r.modelWrites++
	return nil
}

func TestModelCapabilityObservationAcrossRelay(t *testing.T) {
	ctx := context.Background()
	key := &service.APIKey{GroupID: ptrInt64(12)}
	first := &gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{
		12: {{ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
			Status: service.StatusActive, Schedulable: true,
			AccountGroups: []service.AccountGroup{{GroupID: 12, AllowedModels: []string{"served", "upstream"}}},
			Credentials:   map[string]any{"model_mapping": map[string]any{"served": "upstream"}},
			Extra: map[string]any{"model_rate_limits": map[string]any{"upstream": map[string]any{
				"rate_limit_reset_at": time.Now().Add(time.Minute).UTC().Format(time.RFC3339),
				"reason":              "upstream_404_model_not_found",
			}}},
		}},
	}}
	gateway := service.NewOpenAIGatewayService(first, nil, nil, nil, nil, nil, nil, nil, &config.Config{},
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	downstream := &modelNegativeCacheRelayRepo{}
	limits := service.NewRateLimitService(downstream, nil, &config.Config{}, nil, nil)
	relay := &service.Account{ID: 2, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey}

	poolCtx := service.WithCompositeRouteDecision(ctx, service.CompositeRouteDecision{
		Matched: true, Source: service.CompositeRouteSourceAccountPool, PublicModel: "served",
		CandidatePlatforms: []string{service.PlatformAnthropic, service.PlatformOpenAI}, RequiredClaimStrength: service.CompositeClaimExplicit,
	})
	for _, tc := range []struct {
		model, display string
		ctx            context.Context
		status         int
		writes         int
	}{
		{"served", "served", ctx, http.StatusServiceUnavailable, 0},
		{"upstream", "served", poolCtx, http.StatusServiceUnavailable, 0},
		{"unconfigured", "unconfigured", ctx, http.StatusNotFound, 1},
	} {
		reply := classifyNoAccountError(tc.ctx, gateway, key, tc.model, tc.display, service.PlatformOpenAI)
		require.Equal(t, tc.status, reply.Status, tc.model)
		payload, err := json.Marshal(map[string]any{"error": map[string]string{"code": reply.Code, "message": reply.Message}})
		require.NoError(t, err)
		limits.HandleUpstreamModelNotFound(ctx, relay, tc.model, reply.Status, payload)
		require.Equal(t, tc.writes, downstream.modelWrites, tc.model)
	}
}
