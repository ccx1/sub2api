//go:build unit

package service

import (
	"context"
	"testing"
)

func newResolverWithChannelForPlatform(t *testing.T, platform string, pricing []ChannelModelPricing) *ModelPricingResolver {
	t.Helper()
	const groupID = 100
	repo := &mockChannelRepository{
		listAllFn: func(context.Context) ([]Channel, error) {
			return []Channel{{ID: 1, Name: "deepseek-test-channel", Status: StatusActive, GroupIDs: []int64{groupID}, ModelPricing: pricing}}, nil
		},
		getGroupPlatformsFn: func(context.Context, []int64) (map[int64]string, error) {
			return map[int64]string{groupID: platform}, nil
		},
	}
	return NewModelPricingResolver(NewChannelService(repo, nil, nil, nil, nil), newTestBillingServiceForResolver())
}
