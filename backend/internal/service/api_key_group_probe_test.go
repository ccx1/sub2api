//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

func TestMultiGroupProbeExcludesThresholdWithoutWriting(t *testing.T) {
	accountSchedulingThresholdsSF.Forget(SettingKeyAccountSchedulingThresholds)
	accountSchedulingThresholdsCache.Store(&cachedAccountSchedulingThresholds{})
	settings := newMockSettingRepo()
	settings.data[SettingKeyAccountSchedulingThresholds] = `{"openai":80}`
	until := time.Now().Add(time.Hour).Format(time.RFC3339)
	repo := &thresholdSelectionAccountRepoStub{accounts: []Account{{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, GroupIDs: []int64{2}, Extra: map[string]any{"codex_7d_used_percent": 90, "codex_7d_reset_at": until}}}}
	rl := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
	rl.SetSettingService(NewSettingService(settings, &config.Config{}))
	svc := &GatewayService{cfg: &config.Config{}, accountRepo: repo, rateLimitService: rl}
	group := &Group{ID: 2, Platform: PlatformOpenAI, Status: StatusActive, Hydrated: true}
	got, err := svc.ProbeAPIKeyGroup(context.Background(), group, "", "image")
	require.NoError(t, err)
	require.False(t, got.Available)
	require.Zero(t, repo.tempCalls)
	require.Nil(t, repo.accounts[0].TempUnschedulableUntil)
}

func TestMultiGroupProbeNativeFilesAndEndpointCapabilities(t *testing.T) {
	account := Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, GroupIDs: []int64{2}, Extra: map[string]any{"openai_responses_supported": false}}
	repo := &thresholdSelectionAccountRepoStub{accounts: []Account{account}}
	svc := &GatewayService{cfg: &config.Config{}, accountRepo: repo}
	group := &Group{ID: 2, Platform: PlatformOpenAI, Status: StatusActive, Hydrated: true}
	body := []byte(`{"input":[{"type":"input_file","file_id":"native_file"}]}`)
	ctx := WithAPIKeyRequestFiles(WithAPIKeyGroupRequest(context.Background(), "/v1/responses", body), body)
	got, err := svc.ProbeAPIKeyGroup(ctx, group, "", "token")
	require.NoError(t, err)
	require.True(t, got.Available)
	imageBody := []byte(`{"input":[{"type":"input_file","file_id":"native_file"}],"tools":[{"type":"image_generation"}]}`)
	ctx = WithAPIKeyRequestFiles(WithAPIKeyGroupRequest(context.Background(), "/v1/responses", imageBody), imageBody)
	got, err = svc.ProbeAPIKeyGroup(ctx, group, "", "token")
	require.NoError(t, err)
	require.False(t, got.Available)
	ctx = WithAPIKeyRequestFiles(WithAPIKeyGroupRequest(context.Background(), "/v1/chat/completions", body), body)
	got, err = svc.ProbeAPIKeyGroup(ctx, group, "", "token")
	require.NoError(t, err)
	require.True(t, got.Available)
}

func TestMultiGroupProbeDeepseekFilesStayOnOwnerAccount(t *testing.T) {
	cache := &testDeepseekFileCache{files: map[int64]map[string]DeepseekFile{8: {"file_a": {ID: "file_a", AccountID: 2, Origin: "fixture"}}}}
	repo := &thresholdSelectionAccountRepoStub{accounts: []Account{
		{ID: 1, Platform: PlatformDeepseek, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, GroupIDs: []int64{1}},
		{ID: 2, Platform: PlatformDeepseek, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, GroupIDs: []int64{2}},
	}}
	svc := &GatewayService{cfg: &config.Config{}, accountRepo: repo, cache: cache}
	body := []byte(`{"input":[{"type":"input_file","file_id":"file_a"}]}`)
	ctx := context.WithValue(context.Background(), ctxkey.UserID, int64(8))
	ctx = WithAPIKeyRequestFiles(ctx, body)
	for id := int64(1); id <= 2; id++ {
		got, err := svc.ProbeAPIKeyGroup(ctx, &Group{ID: id, Platform: PlatformDeepseek, Status: StatusActive, Hydrated: true}, "", "token")
		require.NoError(t, err)
		require.Equal(t, id == 2, got.Available)
	}
	ctx = context.WithValue(ctx, ctxkey.UserID, int64(9))
	_, err := svc.ProbeAPIKeyGroup(ctx, &Group{ID: 2, Platform: PlatformDeepseek, Status: StatusActive, Hydrated: true}, "", "token")
	require.Error(t, err)
}

func TestMultiGroupContinuationCapturesTermsAndPolicyReloadsPrimary(t *testing.T) {
	svc, key, _ := runtimeGroupFixture()
	svc.userGroupRateRepo = routeGroupRates{denied: map[int64][]string{1: {"primary_denied"}, 2: {"extra_denied"}}, agents: map[int64]*AgentBillingSnapshot{2: {GroupID: 2, CustomerRateMultiplier: .5, SellMultiplier: 2}}}
	svc.SetContinuationGroupResolver(func(context.Context, *APIKey, string) (int64, error) { return 2, nil })
	selected, err := svc.SelectContinuationGroup(context.Background(), key, "resp_fixture")
	require.NoError(t, err)
	require.NotNil(t, selected.AgentPricing)
	require.EqualValues(t, 2, selected.AgentPricing.GroupID)
	svc.groupPolicy = func(context.Context) (bool, error) { return false, nil }
	projected, err := svc.ApplyGroupPolicy(context.Background(), selected)
	require.NoError(t, err)
	require.EqualValues(t, 1, projected.User.UserGroupRPMOverrideGroupID)
	require.Equal(t, []string{"primary_denied"}, projected.User.UserGroupDeniedModels)
	require.Equal(t, []string{"extra_denied"}, selected.User.UserGroupDeniedModels)
}

func TestMultiGroupConstraintDisablesFallbackAndRejectsCrossGroup(t *testing.T) {
	other := int64(2)
	group := &Group{ID: 1, Platform: PlatformAnthropic, ClaudeCodeOnly: true, FallbackGroupID: &other}
	svc := &GatewayService{groupRepo: routeGroupRepo{groups: map[int64]*Group{1: group, 2: {ID: 2, Platform: PlatformAnthropic}}}}
	ctx := WithAPIKeyGroupConstraint(context.Background(), &APIKey{GroupID: &group.ID})
	_, _, err := svc.resolveGatewayGroup(ctx, &group.ID)
	require.ErrorIs(t, err, ErrClaudeCodeOnly)
	_, _, err = svc.resolveGatewayGroup(ctx, &other)
	require.ErrorIs(t, err, ErrGroupNotAllowed)
	group.ClaudeCodeOnly = false
	got, _, err := svc.resolveGatewayGroup(ctx, &group.ID)
	require.NoError(t, err)
	require.Nil(t, got.FallbackGroupID)
	require.NotNil(t, group.FallbackGroupID)
}

func TestMultiGroupProbeUsesCompositeEndpointAndAccountModelRestrictions(t *testing.T) {
	account := Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, GroupIDs: []int64{3}, Credentials: map[string]any{"model_mapping": map[string]any{"text-model": "text-model"}}}
	repo := &thresholdSelectionAccountRepoStub{accounts: []Account{account}}
	resolver := NewCompositeRouteResolver(compositeRouteRepoStub{routes: []CompositeModelRoute{
		{ID: 1, GroupID: 3, PublicModel: "alias", MatchType: CompositeRouteMatchExact, Endpoint: CompositeRouteEndpointResponses, TargetPlatform: PlatformOpenAI, UpstreamModel: "text-model", Enabled: true},
		{ID: 2, GroupID: 3, PublicModel: "alias", MatchType: CompositeRouteMatchExact, Endpoint: CompositeRouteEndpointChatCompletions, TargetPlatform: PlatformDeepseek, UpstreamModel: "text-model", Enabled: true},
	}})
	svc := &GatewayService{cfg: &config.Config{}, accountRepo: repo, compositeResolver: resolver}
	group := &Group{ID: 3, Platform: PlatformComposite, Status: StatusActive, Hydrated: true}
	ctx := WithAPIKeyGroupRequest(context.Background(), "/v1/responses", nil)
	got, err := svc.ProbeAPIKeyGroup(ctx, group, "alias", "token")
	require.NoError(t, err)
	require.True(t, got.Available)
	ctx = WithAPIKeyGroupRequest(context.Background(), "/v1/chat/completions", nil)
	got, err = svc.ProbeAPIKeyGroup(ctx, group, "alias", "token")
	require.NoError(t, err)
	require.False(t, got.Available)
	account.AccountGroups = []AccountGroup{{GroupID: 3, AllowedModels: []string{"another-model"}}}
	repo.accounts = []Account{account}
	ctx = WithAPIKeyGroupRequest(context.Background(), "/v1/responses", nil)
	got, err = svc.ProbeAPIKeyGroup(ctx, group, "alias", "token")
	require.NoError(t, err)
	require.False(t, got.Available)
}

func TestMultiGroupProbeMessagesDispatchMapsOnlyAvailabilityModel(t *testing.T) {
	group := &Group{ID: 2, Platform: PlatformOpenAI, Status: StatusActive, Hydrated: true, AllowMessagesDispatch: true,
		MessagesDispatchModelConfig: OpenAIMessagesDispatchModelConfig{ExactModelMappings: map[string]string{"claude-sonnet-4-5": "gpt-5"}}}
	repo := &thresholdSelectionAccountRepoStub{accounts: []Account{{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, GroupIDs: []int64{2}, Credentials: map[string]any{"model_mapping": map[string]any{"gpt-5": "gpt-5"}}}}}
	svc := &GatewayService{cfg: &config.Config{}, accountRepo: repo}
	ctx := WithAPIKeyGroupRequest(context.Background(), "/v1/messages", nil)
	got, err := svc.ProbeAPIKeyGroup(ctx, group, "claude-sonnet-4-5", "token")
	require.NoError(t, err)
	require.True(t, got.Available)
	group.AllowMessagesDispatch = false
	got, err = svc.ProbeAPIKeyGroup(ctx, group, "claude-sonnet-4-5", "token")
	require.NoError(t, err)
	require.False(t, got.Available)
	group.Platform = PlatformComposite
	ctx = WithResolvedTargetPlatform(ctx, PlatformDeepseek)
	model, allowed := apiKeyMessagesDispatchProbeModel(ctx, group, "claude-sonnet-4-5")
	require.True(t, allowed)
	require.Equal(t, "claude-sonnet-4-5", model)
}
