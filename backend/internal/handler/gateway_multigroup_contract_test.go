package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type multiGroupContractGroups struct {
	service.GroupRepository
	groups map[int64]*service.Group
}

func (r multiGroupContractGroups) GetByIDLite(_ context.Context, id int64) (*service.Group, error) {
	if group := r.groups[id]; group != nil {
		return group, nil
	}
	return nil, service.ErrGroupNotFound
}

func multiGroupContractKey(groups map[int64]*service.Group) *service.APIKey {
	primary := int64(1)
	return &service.APIKey{ID: 50, UserID: 7, Key: "test-multigroup-no-secret", Status: service.StatusActive,
		GroupID: &primary, GroupIDs: []int64{1, 2}, Group: groups[1], User: &service.User{ID: 7, Status: service.StatusActive}}
}

func multiGroupContractKeys(groups map[int64]*service.Group) *service.APIKeyService {
	svc := service.NewAPIKeyService(nil, nil, multiGroupContractGroups{groups: groups}, nil, nil, nil, &config.Config{})
	svc.SetGroupPolicy(keyGroupHandlerPolicy(true))
	return svc
}

func TestMultiGroupModelsUnionFiltersEachGroupAndDoesNotMutateSnapshots(t *testing.T) {
	groups := map[int64]*service.Group{
		1: {ID: 1, Platform: service.PlatformAnthropic, Status: service.StatusActive,
			ModelAllowlist: service.GroupModelAllowlist{Enabled: true, Models: []string{"shared", "a-only"}}},
		2: {ID: 2, Platform: service.PlatformOpenAI, Status: service.StatusActive},
	}
	account := func(id int64, platform string, names ...string) service.Account {
		mapping := map[string]any{}
		for _, name := range names {
			mapping[name] = "upstream-" + name
		}
		return service.Account{ID: id, Platform: platform, Type: service.AccountTypeAPIKey, Status: service.StatusActive,
			Schedulable: true, Credentials: map[string]any{"model_mapping": mapping}}
	}
	h := newGatewayModelsHandlerForTest(&gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{
		1: {account(1, service.PlatformAnthropic, "shared", "a-only", "secret-a")},
		2: {account(2, service.PlatformOpenAI, "shared", "b-only", "secret-b")},
		3: {account(3, service.PlatformOpenAI, "unbound-secret")},
	}})
	key := multiGroupContractKey(groups)
	first, second := *key, *key
	first.User = &service.User{ID: 7, UserGroupDeniedModels: []string{"a-only"}}
	second.User = &service.User{ID: 7, UserGroupDeniedModels: []string{"secret-b"}}
	second.Group, second.GroupID = groups[2], &groups[2].ID
	c, w := newKeyBillingContext(key)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	h.multiGroupModels(c, []*service.APIKey{&second, &first})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	var response gatewayModelsResponseForTest
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	require.Equal(t, []string{"b-only", "shared"}, modelIDsForTest(response.Data))
	require.Equal(t, int64(1), *key.GroupID)
	require.Equal(t, []int64{1, 2}, key.ConfiguredGroupIDs())
	require.Equal(t, []string{"a-only"}, first.User.UserGroupDeniedModels)
	require.Equal(t, []string{"secret-b"}, second.User.UserGroupDeniedModels)
}

func TestMultiGroupBillingSchemaDeclaresDynamicGroupsWithoutScalarQuote(t *testing.T) {
	groups := map[int64]*service.Group{
		1: {ID: 1, Name: "primary", Platform: service.PlatformOpenAI, Status: service.StatusActive, RateMultiplier: 0.75},
		2: {ID: 2, Name: "extra", Platform: service.PlatformAnthropic, Status: service.StatusActive, RateMultiplier: 0.25},
	}
	key := multiGroupContractKey(groups)
	h := newKeyBillingHandler(nil)
	h.apiKeyService = multiGroupContractKeys(groups)
	c, w := newKeyBillingContext(key)
	h.KeyBillingInfo(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &fields))
	require.JSONEq(t, `2`, string(fields["schema_version"]))
	require.JSONEq(t, `"multi_group"`, string(fields["billing_mode"]))
	for _, scalar := range []string{"group_rate_multiplier", "resolved_rate_multiplier", "effective_rate_multiplier", "group_id"} {
		require.NotContains(t, fields, scalar, "a fixed primary quote must not masquerade as the price of every request")
	}
	var response multiGroupKeyBillingInfo
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	require.Len(t, response.Groups, 2)
	require.Equal(t, 0.25, response.MinRateMultiplier)
	require.Equal(t, 0.75, response.MaxRateMultiplier)
	byID := map[int64]float64{}
	for _, group := range response.Groups {
		byID[group.GroupID] = group.EffectiveRateMultiplier
	}
	require.Equal(t, map[int64]float64{1: 0.75, 2: 0.25}, byID)
	require.NotContains(t, w.Body.String(), key.Key)
}

func TestMultiGroupContinuationUsesOwnerGroupAndRejectsRevokedOrForeign(t *testing.T) {
	groups := map[int64]*service.Group{
		1: {ID: 1, Platform: service.PlatformOpenAI, Status: service.StatusActive, RateMultiplier: 0.1},
		2: {ID: 2, Platform: service.PlatformOpenAI, Status: service.StatusActive, RateMultiplier: 0.9},
	}
	key := multiGroupContractKey(groups)
	h := newKeyBillingHandler(nil)
	h.apiKeyService = multiGroupContractKeys(groups)
	h.apiKeyService.SetContinuationGroupResolver(h.apiKeyContinuationGroup)
	require.NoError(t, h.openAIGatewayService.BindOpenAIHTTPResponseOwner(context.Background(), 2, "resp_multigroup_contract", key.UserID, key.ID))
	selected, err := h.apiKeyService.SelectContinuationGroup(context.Background(), key, "resp_multigroup_contract")
	require.NoError(t, err)
	require.Equal(t, int64(2), *selected.GroupID, "owner remains selected even when another group is cheaper")
	require.Equal(t, int64(1), *key.GroupID)
	foreign := *key
	foreign.UserID, foreign.User = 99, &service.User{ID: 99, Status: service.StatusActive}
	_, err = h.apiKeyService.SelectContinuationGroup(context.Background(), &foreign, "resp_multigroup_contract")
	require.Error(t, err)
	require.Equal(t, "previous_response_not_found", infraerrors.Reason(err))
	revoked := *key
	revoked.GroupIDs = []int64{1}
	_, err = h.apiKeyService.SelectContinuationGroup(context.Background(), &revoked, "resp_multigroup_contract")
	require.Error(t, err)
	_, err = h.apiKeyService.SelectContinuationGroup(context.Background(), key, "resp_unknown")
	require.Error(t, err)
	require.NoError(t, h.openAIGatewayService.BindOpenAIHTTPResponseOwner(context.Background(), 1, "resp_multigroup_contract", key.UserID, key.ID))
	_, err = h.apiKeyService.SelectContinuationGroup(context.Background(), key, "resp_multigroup_contract")
	require.Error(t, err)
	require.Equal(t, "RESPONSE_GROUP_AMBIGUOUS", infraerrors.Reason(err))
}
