//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

func TestWithoutCompositeRouteContextPreservesRequestScope(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.RequestID, "request-1")
	ctx = WithCompositeRouteDecision(ctx, CompositeRouteDecision{
		Matched: true, TargetPlatform: PlatformOpenAI, UpstreamModel: "upstream", PublicModel: "alias", Source: CompositeRouteSourceAccount,
	})
	clean := WithoutCompositeRouteContext(ctx)
	_, present := ResolvedTargetPlatformFromContext(clean)
	require.False(t, present)
	_, present = ResolvedUpstreamModelFromContext(clean)
	require.False(t, present)
	_, present = RequestedPublicModelFromContext(clean)
	require.False(t, present)
	_, present = CompositeRouteSourceFromContext(clean)
	require.False(t, present)
	require.Equal(t, "request-1", clean.Value(ctxkey.RequestID))
	_, present = ResolvedTargetPlatformFromContext(ctx)
	require.True(t, present)
	require.Nil(t, WithoutCompositeRouteContext(nil))
}
