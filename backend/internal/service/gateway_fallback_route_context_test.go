//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

func TestGatewayFallbackClearsOldCompositeRouteAndCarriesEffectiveGroup(t *testing.T) {
	for _, loadAware := range []bool{false, true} {
		t.Run(map[bool]string{false: "legacy", true: "load_aware"}[loadAware], func(t *testing.T) {
			f := newLoadAwareRestrictionFixture(t, false, nil, nil)
			fallbackID := int64(11)
			original := &Group{ID: f.groupID, Platform: PlatformComposite, Status: StatusActive, Hydrated: true,
				ClaudeCodeOnly: true, FallbackGroupID: &fallbackID}
			fallback := &Group{ID: fallbackID, Platform: PlatformAnthropic, Status: StatusActive, Hydrated: true}
			f.svc.groupRepo = &mockGroupRepoForGateway{groups: map[int64]*Group{f.groupID: original, fallbackID: fallback}}
			f.svc.channelService = nil
			f.svc.cfg.Gateway.Scheduling.LoadBatchEnabled = loadAware
			ctx := context.WithValue(context.Background(), ctxkey.Group, original)
			ctx = WithCompositeRouteDecision(ctx, CompositeRouteDecision{Matched: true, TargetPlatform: PlatformOpenAI,
				UpstreamModel: "gpt-5.4", PublicModel: "claude-fable-5-1", Source: CompositeRouteSourceAccount})
			selected, err := f.svc.SelectAccountWithLoadAwareness(ctx, &f.groupID, "", "gpt-5.4", nil, "", 0)
			require.NoError(t, err)
			require.NotNil(t, selected)
			if selected.ReleaseFunc != nil {
				defer selected.ReleaseFunc()
			}
			require.Equal(t, PlatformAnthropic, selected.Account.Platform)
			require.Equal(t, fallbackID, selected.EffectiveGroup.ID)
			_, present := ResolvedTargetPlatformFromContext(selected.SelectionCtx)
			require.False(t, present)
			_, present = ResolvedUpstreamModelFromContext(selected.SelectionCtx)
			require.False(t, present)
			oldPlatform, present := ResolvedTargetPlatformFromContext(ctx)
			require.True(t, present)
			require.Equal(t, PlatformOpenAI, oldPlatform)
		})
	}
}
