//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInflightCompositePoolPricesConcreteTargets(t *testing.T) {
	deps := newInflightEstimateGateway(t, nil).inflightEstimateDeps()
	id := int64(70)
	key := &APIKey{User: &User{ID: 2}, GroupID: &id, Group: &Group{ID: id, Platform: PlatformComposite, RateMultiplier: 1}}
	req := InflightEstimateRequest{Model: "shared-alias", BodyBytes: 4000, MaxTokens: 1000}
	ctx := WithCompositeCandidatePlatforms(context.Background(), []string{PlatformOpenAI, PlatformAnthropic})
	models := map[string]string{PlatformOpenAI: "glm-5.3-flash", PlatformAnthropic: "claude-sonnet-4-5"}
	accounts := []Account{}
	for platform, model := range models {
		accounts = append(accounts, Account{Platform: platform, Type: AccountTypeAPIKey,
			Credentials: map[string]any{"model_mapping": map[string]any{req.Model: model}}})
	}
	deps.listPool = func(_ context.Context, groupID *int64, platforms []string) ([]Account, error) {
		require.Equal(t, &id, groupID)
		require.ElementsMatch(t, []string{PlatformOpenAI, PlatformAnthropic}, platforms)
		return accounts, nil
	}
	deps.resolveMapping = func(ctx context.Context, groupID int64, model string) ChannelMappingResult {
		platform, ok := ResolvedTargetPlatformFromContext(ctx)
		require.True(t, ok)
		require.Equal(t, id, groupID)
		return ChannelMappingResult{MappedModel: models[platform]}
	}
	cheap := deps.estimateOne(ctx, key, models[PlatformOpenAI], req, 1, 1)
	expensive := deps.estimateOne(ctx, key, models[PlatformAnthropic], req, 1, 1)
	require.Positive(t, cheap)
	require.Greater(t, expensive, cheap)
	cost, ok := deps.estimate(ctx, key, req)
	require.True(t, ok)
	require.InDelta(t, expensive, cost, 1e-12)
	cost, ok = deps.estimate(WithCompositePoolDeniedPlatforms(ctx, []string{PlatformAnthropic}), key, req)
	require.True(t, ok)
	require.InDelta(t, cheap, cost, 1e-12)
	accounts = nil
	_, ok = deps.estimate(ctx, key, req)
	require.False(t, ok)
	deps.listPool = func(context.Context, *int64, []string) ([]Account, error) {
		return nil, errors.New("snapshot unavailable")
	}
	_, ok = deps.estimate(ctx, key, req)
	require.False(t, ok)
}
