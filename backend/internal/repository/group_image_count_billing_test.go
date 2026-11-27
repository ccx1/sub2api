package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGroupImageCountBillingPersistsThroughAuthentication(t *testing.T) {
	keys, client := newAPIKeyRepoSQLite(t)
	ctx := context.Background()
	groups := newGroupRepositoryWithSQL(client, nil)
	group := &service.Group{
		Name: "image-count", Platform: service.PlatformOpenAI,
		Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard,
		AllowImageGeneration: true, ImageCountBilling: true,
		SecurityPolicyEnabled: true, SecurityPolicyMode: service.SecurityPolicyModeBlockRequest,
	}
	require.NoError(t, groups.Create(ctx, group))
	u := mustCreateAPIKeyRepoUser(t, ctx, client, "image-count@example.invalid")
	key := &service.APIKey{UserID: u.ID, Key: "image-count-fixture", Name: "fixture", GroupID: &group.ID, Status: service.StatusActive}
	require.NoError(t, keys.Create(ctx, key))

	for _, enabled := range []bool{true, false} {
		group.ImageCountBilling = enabled
		require.NoError(t, groups.Update(ctx, group))
		loaded, err := keys.GetByKeyForAuth(ctx, key.Key)
		require.NoError(t, err)
		require.Equal(t, enabled, loaded.Group.ImageCountBilling)
		require.True(t, loaded.Group.SecurityPolicyEnabled)
		read, err := groups.GetByIDLite(ctx, group.ID)
		require.NoError(t, err)
		require.Equal(t, enabled, read.ImageCountBilling)
	}
}
