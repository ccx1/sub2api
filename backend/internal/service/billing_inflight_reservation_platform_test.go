//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAIInflightCompositeUsesResolvedPlatformSnapshot(t *testing.T) {
	groupID := int64(44)
	base := newInflightEstimateGateway(t, nil)
	snapshot := &inflightSnapshotCacheStub{byBucket: map[string][]Account{
		inflightBucketKey(groupID, PlatformKimi): {{ID: 44, Platform: PlatformKimi, Type: AccountTypeAPIKey,
			Status: StatusActive, Schedulable: true, Credentials: map[string]any{
				"model_mapping": map[string]any{"inflight-local-alias": "glm-5.3"},
			}}},
	}}
	repo := attachInflightSnapshot(base, snapshot)
	svc := &OpenAIGatewayService{cfg: base.cfg, billingService: base.billingService,
		resolver: base.resolver, schedulerSnapshot: base.schedulerSnapshot}
	key := &APIKey{GroupID: &groupID, Group: &Group{ID: groupID, Platform: PlatformComposite}}
	ctx := WithResolvedTargetPlatform(context.Background(), PlatformKimi)
	models := svc.inflightEstimateDeps().accountMappedModels(ctx, key, "inflight-local-alias")
	require.Equal(t, []string{"glm-5.3"}, models)
	require.Positive(t, snapshot.reads.Load())
	require.Zero(t, repo.dbCalls.Load())
}

func TestWithoutInflightReservationPreservesParentContext(t *testing.T) {
	type markerKey struct{}
	base := context.WithValue(context.Background(), markerKey{}, "keep")
	reservation := &InflightReservation{}
	ctx := WithInflightReservation(base, reservation)
	cleared := WithoutInflightReservation(ctx)
	require.Nil(t, InflightReservationFromContext(cleared))
	require.Same(t, reservation, InflightReservationFromContext(ctx))
	require.Equal(t, "keep", cleared.Value(markerKey{}))
	require.Nil(t, WithoutInflightReservation(nil))
}
