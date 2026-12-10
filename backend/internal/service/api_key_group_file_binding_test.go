//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

func multiGroupFileBindingContext(user int64, ids ...string) context.Context {
	ctx := context.WithValue(context.Background(), ctxkey.UserID, user)
	return context.WithValue(ctx, apiKeyRequestFilesKey{}, ids)
}

func multiGroupFileBindingFixture() (*APIKeyService, *APIKey, *GatewayService, *testDeepseekFileCache) {
	keys, key, _ := runtimeGroupFixture()
	groups := keys.groupRepo.(routeGroupRepo).groups
	groups[1].Hydrated, groups[2].Hydrated = true, true
	groups[1].RateMultiplier = .01
	groups[2].Platform, groups[2].RateMultiplier = PlatformDeepseek, 5
	cache := &testDeepseekFileCache{files: map[int64]map[string]DeepseekFile{
		key.UserID: {"file_ds": {ID: "file_ds", AccountID: 2, Origin: DefaultDeepseekBaseURL}},
	}}
	repo := &thresholdSelectionAccountRepoStub{accounts: []Account{
		{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, GroupIDs: []int64{1}},
		{ID: 2, Platform: PlatformDeepseek, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, GroupIDs: []int64{2}},
	}}
	gateway := &GatewayService{cfg: &config.Config{}, accountRepo: repo, groupRepo: keys.groupRepo, cache: cache}
	keys.SetGroupRouter(gateway)
	return keys, key, gateway, cache
}

func TestMultiGroupFileBindingKnownOwnerDefeatsCheaperNativeGroup(t *testing.T) {
	keys, key, _, _ := multiGroupFileBindingFixture()
	ctx := multiGroupFileBindingContext(key.UserID, "file_ds")
	selected, err := keys.SelectRequestGroup(ctx, key, nil, "token", nil, nil, false)
	require.NoError(t, err)
	require.EqualValues(t, 2, *selected.GroupID)
	require.EqualValues(t, 1, *key.GroupID)
}

func TestMultiGroupFileBindingUnknownNativePreservedAndDeepseekRefused(t *testing.T) {
	keys, key, gateway, _ := multiGroupFileBindingFixture()
	ctx := multiGroupFileBindingContext(key.UserID, "file_native")
	owner, err := gateway.apiKeyGroupFileOwner(ctx)
	require.NoError(t, err)
	require.Zero(t, owner)
	selected, err := keys.SelectRequestGroup(ctx, key, nil, "token", nil, nil, false)
	require.NoError(t, err)
	require.EqualValues(t, 1, *selected.GroupID)
	_, err = gateway.ProbeAPIKeyGroup(ctx, keys.groupRepo.(routeGroupRepo).groups[2], "", "token")
	require.ErrorIs(t, err, errDeepseekFileNotFound)
}

func TestMultiGroupFileBindingWrongUserCannotReadDeepseekFile(t *testing.T) {
	keys, key, gateway, _ := multiGroupFileBindingFixture()
	ctx := multiGroupFileBindingContext(key.UserID+1, "file_ds")
	owner, err := gateway.apiKeyGroupFileOwner(ctx)
	require.NoError(t, err)
	require.Zero(t, owner, "user-scoped lookup must not disclose another user's file existence")
	_, err = gateway.ProbeAPIKeyGroup(ctx, keys.groupRepo.(routeGroupRepo).groups[2], "", "token")
	require.ErrorIs(t, err, errDeepseekFileNotFound)
}

func TestMultiGroupFileBindingMixedKnownUnknownOrOwnerRejectsAllCandidates(t *testing.T) {
	for _, name := range []string{"unknown", "different_account", "different_origin", "broken_record"} {
		t.Run(name, func(t *testing.T) {
			keys, key, gateway, cache := multiGroupFileBindingFixture()
			second := DeepseekFile{ID: "file_other", AccountID: 2, Origin: DefaultDeepseekBaseURL}
			switch name {
			case "different_account":
				second.AccountID = 3
			case "different_origin":
				second.Origin = "https://other.fixture"
			case "broken_record":
				second.AccountID = 0
			}
			if name != "unknown" {
				cache.files[key.UserID][second.ID] = second
			}
			ctx := multiGroupFileBindingContext(key.UserID, "file_ds", "file_other")
			_, err := gateway.apiKeyGroupFileOwner(ctx)
			require.Error(t, err)
			_, err = keys.SelectRequestGroup(ctx, key, nil, "token", nil, nil, false)
			require.Error(t, err)
		})
	}
}

func TestMultiGroupFileBindingStoreFailureCannotChooseNativeFallback(t *testing.T) {
	keys, key, gateway, cache := multiGroupFileBindingFixture()
	cache.getErr = errors.New("ownership unavailable")
	ctx := multiGroupFileBindingContext(key.UserID, "file_native")
	_, err := gateway.apiKeyGroupFileOwner(ctx)
	require.ErrorIs(t, err, errDeepseekFileStore)
	_, err = keys.SelectRequestGroup(ctx, key, nil, "token", nil, nil, false)
	require.Error(t, err)
	_, err = gateway.apiKeyGroupFileOwner(context.Background())
	require.NoError(t, err, "requests without file references must not access the store")
}

func TestMultiGroupFileBindingMissingStoreAllowsNativeButNotDeepseek(t *testing.T) {
	keys, key, gateway, _ := multiGroupFileBindingFixture()
	gateway.cache = nil
	ctx := multiGroupFileBindingContext(key.UserID, "file_native")
	owner, err := gateway.apiKeyGroupFileOwner(ctx)
	require.NoError(t, err)
	require.Zero(t, owner)
	selected, err := keys.SelectRequestGroup(ctx, key, nil, "token", nil, nil, false)
	require.NoError(t, err)
	require.EqualValues(t, 1, *selected.GroupID)
	_, err = gateway.ProbeAPIKeyGroup(ctx, keys.groupRepo.(routeGroupRepo).groups[2], "", "token")
	require.ErrorIs(t, err, errDeepseekFileStore)
}

func TestMultiGroupFileBindingStandaloneRouteUsesSameOwner(t *testing.T) {
	_, key, gateway, _ := multiGroupFileBindingFixture()
	ctx := WithDeepseekGroupFile(multiGroupFileBindingContext(key.UserID), "file_ds")
	owner, err := gateway.apiKeyGroupFileOwner(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 2, owner)
}
