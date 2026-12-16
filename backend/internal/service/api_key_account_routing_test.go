//go:build unit

package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/patrickmn/go-cache"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyAccountConstraintIntersectionAndIsolation(t *testing.T) {
	groupID := int64(2)
	key := &APIKey{GroupID: &groupID, AllowedAccountIDs: []int64{30, 20}}
	ctx := WithAPIKeyGroupConstraint(context.Background(), key)
	key.AllowedAccountIDs[0] = 10
	accounts := []Account{{ID: 10, GroupIDs: []int64{2}}, {ID: 20, GroupIDs: []int64{1}}, {ID: 30, GroupIDs: []int64{2}}}
	filtered := filterAPIKeyGroupAccounts(ctx, accounts)
	require.Len(t, filtered, 1)
	require.EqualValues(t, 30, filtered[0].ID)
	require.EqualValues(t, 10, accounts[0].ID)
	require.True(t, apiKeyAllowsAccountID(WithAPIKeyGroupConstraint(ctx, &APIKey{}), 30))
	narrowed := WithAPIKeyGroupConstraint(ctx, &APIKey{AllowedAccountIDs: []int64{99}})
	require.True(t, apiKeyAccountsRestricted(narrowed))
	require.Empty(t, filterAPIKeyGroupAccounts(narrowed, accounts))
	require.False(t, apiKeyAllowsAccountID(narrowed, 99))
	require.NotEqual(t, modelAvailabilityDiagnosisContextKey(context.Background()), modelAvailabilityDiagnosisContextKey(narrowed))
	for _, ids := range [][]int64{nil, {}} {
		plain := WithAPIKeyGroupConstraint(context.Background(), &APIKey{AllowedAccountIDs: ids})
		require.False(t, apiKeyAccountsRestricted(plain))
		require.Len(t, filterAPIKeyGroupAccounts(plain, accounts), 3)
	}
}

func TestAPIKeyAccountConstraintProbeAndCatalogCannotReuseUnrestrictedCache(t *testing.T) {
	accounts := []Account{{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive,
		Schedulable: true, GroupIDs: []int64{2}, Credentials: map[string]any{"model_mapping": map[string]any{"fixture-model": "fixture-model"}}}}
	repo := &apiKeyPolicyCatalogRepo{thresholdSelectionAccountRepoStub: thresholdSelectionAccountRepoStub{accounts: accounts}}
	svc := &GatewayService{cfg: &config.Config{}, accountRepo: repo, modelsListCache: cache.New(time.Minute, time.Minute), modelsListCacheTTL: time.Minute}
	group := &Group{ID: 2, Platform: PlatformOpenAI, Status: StatusActive, Hydrated: true}
	require.Contains(t, svc.GetAvailableModels(context.Background(), &group.ID, PlatformOpenAI), "fixture-model")
	for _, id := range []int64{1, 99, 1} {
		ctx := WithAPIKeyGroupConstraint(context.Background(), &APIKey{GroupID: &group.ID, AllowedAccountIDs: []int64{id}})
		probe, err := svc.ProbeAPIKeyGroup(ctx, group, "fixture-model", "token")
		require.NoError(t, err)
		require.Equal(t, id == 1, probe.Available)
		models := svc.GetAvailableModels(ctx, &group.ID, PlatformOpenAI)
		if id == 1 {
			require.Contains(t, models, "fixture-model")
		} else {
			require.NotNil(t, models)
			require.Empty(t, models)
		}
	}
	repo.accounts[0].Platform = PlatformGrok
	ctx := WithAPIKeyGroupConstraint(context.Background(), &APIKey{AllowedAccountIDs: []int64{1}})
	models := svc.GetAvailableModels(ctx, &group.ID, PlatformOpenAI)
	require.NotNil(t, models)
	require.Empty(t, models, "a different platform cannot resurrect the default model directory")
}

func TestAPIKeyAccountAuthSnapshotRoundtripAndOldVersionRejected(t *testing.T) {
	svc := &APIKeyService{}
	key := &APIKey{ID: 10, UserID: 20, User: &User{ID: 20}, AllowedAccountIDs: []int64{7, 8}}
	snapshot := svc.snapshotFromAPIKey(context.Background(), key)
	key.AllowedAccountIDs[0] = 99
	require.Equal(t, []int64{7, 8}, snapshot.AllowedAccountIDs)
	payload, err := json.Marshal(APIKeyAuthCacheEntry{Snapshot: snapshot})
	require.NoError(t, err)
	var entry APIKeyAuthCacheEntry
	require.NoError(t, json.Unmarshal(payload, &entry))
	first, hit, err := svc.applyAuthCacheEntry("synthetic-key", &entry)
	require.NoError(t, err)
	require.True(t, hit)
	first.AllowedAccountIDs[0] = 88
	second, hit, err := svc.applyAuthCacheEntry("synthetic-key", &entry)
	require.NoError(t, err)
	require.True(t, hit)
	require.Equal(t, []int64{7, 8}, second.AllowedAccountIDs)
	entry.Snapshot.Version = 33
	_, hit, err = svc.applyAuthCacheEntry("synthetic-key", &entry)
	require.NoError(t, err)
	require.False(t, hit)
}

func TestAPIKeyAccountPreviousResponseCannotMoveOrDeleteOwner(t *testing.T) {
	svc := &OpenAIGatewayService{cfg: &config.Config{}}
	store := svc.getOpenAIWSStateStore()
	ctx := WithAPIKeyGroupConstraint(context.Background(), &APIKey{AllowedAccountIDs: []int64{7, 8}})
	require.NoError(t, store.BindResponseAccount(ctx, 0, "resp_allowed", 7, time.Minute))
	require.NoError(t, store.BindResponseAccount(ctx, 0, "resp_outside", 99, time.Minute))
	narrowed, err := svc.restrictAPIKeyPreviousResponse(ctx, nil, "resp_allowed")
	require.NoError(t, err)
	require.True(t, apiKeyAllowsAccountID(narrowed, 7))
	require.False(t, apiKeyAllowsAccountID(narrowed, 8))
	_, err = svc.restrictAPIKeyPreviousResponse(ctx, nil, "resp_outside")
	require.Error(t, err)
	owner, err := store.GetResponseAccount(ctx, 0, "resp_outside")
	require.NoError(t, err)
	require.EqualValues(t, 99, owner)
	_, err = svc.restrictAPIKeyPreviousResponse(ctx, nil, "resp_missing")
	require.Error(t, err)
	_, err = svc.restrictAPIKeyPreviousResponse(context.Background(), nil, "resp_missing")
	require.NoError(t, err)
	scheduler := &defaultOpenAIAccountScheduler{service: svc}
	allowed, reason := scheduler.isAccountRequestCompatibleReason(ctx, &Account{ID: 99}, OpenAIAccountScheduleRequest{})
	require.False(t, allowed)
	require.Equal(t, "api_key_account_constraint", reason)
}

func TestAPIKeyAccountGrokPreviousResponseRemainsStickySeed(t *testing.T) {
	resetOpenAIAdvancedSchedulerSettingCacheForTest()
	groupID := int64(10113)
	ctx := WithAPIKeyGroupConstraint(context.Background(), &APIKey{AllowedAccountIDs: []int64{36041}})
	cfg := &config.Config{}
	cfg.Gateway.Scheduling.LoadBatchEnabled = false
	svc := &OpenAIGatewayService{
		accountRepo: schedulerTestOpenAIAccountRepo{accounts: []Account{{
			ID: 36041, Platform: PlatformGrok, Type: AccountTypeOAuth,
			Status: StatusActive, Schedulable: true, Concurrency: 1,
		}}},
		cache: &schedulerTestGatewayCache{}, cfg: cfg,
		concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{}),
	}
	selection, _, err := svc.SelectAccountWithSchedulerForCapability(ctx, &groupID,
		"resp_grok_without_openai_owner", "", "grok-4.3", nil, OpenAIUpstreamTransportAny,
		OpenAIEndpointCapabilityChatCompletions, false, false, false, PlatformGrok)
	require.NoError(t, err)
	require.NotNil(t, selection)
	require.NotNil(t, selection.Account)
	require.EqualValues(t, 36041, selection.Account.ID)
	if selection.ReleaseFunc != nil {
		selection.ReleaseFunc()
	}
}

type apiKeyAllowedAccountRepo struct {
	AccountRepository
	accounts []*Account
	ids      []int64
}

type apiKeyPolicyCatalogRepo struct {
	thresholdSelectionAccountRepoStub
}

func (r *apiKeyPolicyCatalogRepo) ListSchedulableByGroupID(_ context.Context, groupID int64) ([]Account, error) {
	var out []Account
	for _, account := range r.accounts {
		if account.matchesSchedulingGroup(&groupID) {
			out = append(out, account)
		}
	}
	return out, nil
}

func (r *apiKeyAllowedAccountRepo) GetByIDs(_ context.Context, ids []int64) ([]*Account, error) {
	r.ids = append([]int64{}, ids...)
	return r.accounts, nil
}

func TestAdminAPIKeyAccountUpdateMasksValidationAndDeletedID(t *testing.T) {
	existing := &APIKey{ID: 1, Key: "synthetic-key", AllowedAccountIDs: []int64{99}, Usage5h: 8}
	repo := &modelPolicyAPIKeyRepoStub{apiKeyRepoStubForGroupUpdate: apiKeyRepoStubForGroupUpdate{key: existing}}
	accounts := &apiKeyAllowedAccountRepo{accounts: []*Account{{ID: 7}}}
	invalidator := &authCacheInvalidatorStub{}
	svc := &adminServiceImpl{apiKeyRepo: repo, accountRepo: accounts, authCacheInvalidator: invalidator}
	selected := []int64{99, 7}
	result, err := svc.AdminUpdateAPIKeySettings(context.Background(), 1, AdminUpdateAPIKeySettingsInput{AllowedAccountIDs: &selected})
	require.NoError(t, err)
	require.Equal(t, []int64{7}, accounts.ids)
	require.Equal(t, APIKeyUpdateFields{AllowedAccountIDs: true}, repo.fields)
	require.Equal(t, []int64{99, 7}, result.APIKey.AllowedAccountIDs)
	require.Equal(t, []string{"synthetic-key"}, invalidator.keys)
	selected[1] = 88
	require.Equal(t, []int64{99, 7}, result.APIKey.AllowedAccountIDs)
	require.Equal(t, []int64{99}, existing.AllowedAccountIDs)
	for _, ids := range [][]int64{{0}, {-1}, {1, 1}, make([]int64, 201)} {
		require.Error(t, (AdminUpdateAPIKeySettingsInput{AllowedAccountIDs: &ids}).Validate())
	}
	selected = []int64{88}
	_, err = svc.AdminUpdateAPIKeySettings(context.Background(), 1, AdminUpdateAPIKeySettingsInput{AllowedAccountIDs: &selected})
	require.Error(t, err)
	selected = []int64{}
	result, err = svc.AdminUpdateAPIKeySettings(context.Background(), 1, AdminUpdateAPIKeySettingsInput{AllowedAccountIDs: &selected})
	require.NoError(t, err)
	require.Empty(t, result.APIKey.AllowedAccountIDs)
}
