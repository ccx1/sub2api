//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type routeGroupRepo struct {
	GroupRepository
	groups map[int64]*Group
	err    error
}

func (r routeGroupRepo) GetByIDLite(_ context.Context, id int64) (*Group, error) {
	if r.err != nil {
		return nil, r.err
	}
	g := r.groups[id]
	if g == nil {
		return nil, ErrGroupNotFound
	}
	return g, nil
}

type routeGroupProbe struct {
	states map[int64]APIKeyGroupAvailability
	calls  []int64
}

func (r *routeGroupProbe) ProbeAPIKeyGroup(_ context.Context, group *Group, _, _ string) (APIKeyGroupAvailability, error) {
	r.calls = append(r.calls, group.ID)
	return r.states[group.ID], nil
}

type routeGroupRates struct {
	UserGroupRateRepository
	rates  map[int64]float64
	denied map[int64][]string
	agents map[int64]*AgentBillingSnapshot
}

func (r routeGroupRates) GetByUserAndGroup(_ context.Context, _, id int64) (*float64, error) {
	v, ok := r.rates[id]
	if !ok {
		return nil, nil
	}
	return &v, nil
}
func (r routeGroupRates) GetRPMOverrideByUserAndGroup(_ context.Context, _, id int64) (*int, error) {
	v := int(id)
	return &v, nil
}
func (r routeGroupRates) GetDeniedModelsByUserAndGroup(_ context.Context, _, id int64) ([]string, error) {
	return r.denied[id], nil
}
func (r routeGroupRates) GetAgentBillingTerms(_ context.Context, _, id int64) (*AgentBillingSnapshot, error) {
	return r.agents[id], nil
}
func (r routeGroupRates) GetAgentSellingMultipliers(context.Context, int64) (map[int64]float64, error) {
	return nil, nil
}

type routeGroupSubscriptions struct {
	UserSubscriptionRepository
	err error
	sub *UserSubscription
}

func (r routeGroupSubscriptions) GetActiveByUserIDAndGroupID(context.Context, int64, int64) (*UserSubscription, error) {
	return r.sub, r.err
}

func runtimeGroupFixture() (*APIKeyService, *APIKey, *routeGroupProbe) {
	one, two := &Group{ID: 1, Status: StatusActive, RateMultiplier: 1, Platform: PlatformOpenAI}, &Group{ID: 2, Status: StatusActive, RateMultiplier: .5, Platform: PlatformOpenAI}
	probe := &routeGroupProbe{states: map[int64]APIKeyGroupAvailability{1: {Available: true}, 2: {Available: true}}}
	svc := &APIKeyService{groupRepo: routeGroupRepo{groups: map[int64]*Group{1: one, 2: two}},
		groupPolicy: func(context.Context) (bool, error) { return true, nil }, groupRouter: probe,
		userGroupRateRepo: routeGroupRates{}}
	key := &APIKey{ID: 7, UserID: 8, GroupID: &one.ID, GroupIDs: []int64{1, 2}, Group: one, User: &User{ID: 8, Status: StatusActive, Balance: 10}}
	return svc, key, probe
}

func TestMultiGroupRuntimeSelectsPriceAvailabilityAndLoad(t *testing.T) {
	svc, key, probe := runtimeGroupFixture()
	ctx := context.Background()
	selected, err := svc.SelectRequestGroup(ctx, key, []string{"gpt-5"}, "token", nil, nil, false)
	require.NoError(t, err)
	require.EqualValues(t, 2, *selected.GroupID)
	probe.states[2] = APIKeyGroupAvailability{Available: true, Busy: true}
	selected, err = svc.SelectRequestGroup(ctx, key, nil, "token", nil, nil, false)
	require.NoError(t, err)
	require.EqualValues(t, 1, *selected.GroupID)
	probe.states[2] = APIKeyGroupAvailability{}
	selected, err = svc.SelectRequestGroup(ctx, key, nil, "token", nil, nil, false)
	require.NoError(t, err)
	require.EqualValues(t, 1, *selected.GroupID)
	require.EqualValues(t, 1, *key.GroupID)
	require.Equal(t, []int64{1, 2}, key.GroupIDs)
	selected.User.UserGroupRPMOverrideGroupID = 99
	require.Zero(t, key.User.UserGroupRPMOverrideGroupID)
}

func TestMultiGroupRuntimePolicyProjectionAndPin(t *testing.T) {
	svc, key, probe := runtimeGroupFixture()
	ctx := context.Background()
	selected, err := svc.SelectRequestGroup(ctx, key, nil, "token", nil, nil, false)
	require.NoError(t, err)
	svc.groupPolicy = func(context.Context) (bool, error) { return false, nil }
	projected, err := svc.ApplyGroupPolicy(ctx, selected)
	require.NoError(t, err)
	require.EqualValues(t, 1, *projected.GroupID)
	require.Equal(t, []int64{1}, projected.GroupIDs)
	_, err = svc.PinAPIKeyGroup(ctx, key, 2)
	require.Error(t, err)
	probe.calls = nil
	projected, err = svc.SelectRequestGroup(ctx, key, nil, "token", nil, nil, false)
	require.NoError(t, err)
	require.EqualValues(t, 1, *projected.GroupID)
	require.Empty(t, probe.calls)
	svc.groupPolicy = func(context.Context) (bool, error) { return false, errors.New("store down") }
	_, err = svc.SelectRequestGroup(ctx, key, nil, "token", nil, nil, false)
	require.Error(t, err)
	require.Equal(t, []int64{1, 2}, key.GroupIDs)
}

func TestMultiGroupRuntimeUsesAgentPriceAndCandidateRestrictions(t *testing.T) {
	svc, key, _ := runtimeGroupFixture()
	ctx := context.Background()
	svc.userGroupRateRepo = routeGroupRates{agents: map[int64]*AgentBillingSnapshot{2: {GroupID: 2, SellMultiplier: 3, CustomerRateMultiplier: .5}}}
	selected, err := svc.SelectRequestGroup(ctx, key, nil, "token", nil, nil, false)
	require.NoError(t, err)
	require.EqualValues(t, 1, *selected.GroupID)
	svc.userGroupRateRepo = routeGroupRates{rates: map[int64]float64{2: 0}}
	selected, err = svc.SelectRequestGroup(ctx, key, nil, "token", nil, nil, false)
	require.NoError(t, err)
	require.EqualValues(t, 2, *selected.GroupID)
	svc.userGroupRateRepo = routeGroupRates{denied: map[int64][]string{2: {"gpt-5"}}}
	selected, err = svc.SelectRequestGroup(ctx, key, []string{"gpt-5"}, "token", nil, nil, false)
	require.NoError(t, err)
	require.EqualValues(t, 1, *selected.GroupID)
	require.Empty(t, key.User.UserGroupDeniedModels)
	_, err = svc.SelectRequestGroup(ctx, key, nil, "token", nil, func(*APIKey) bool { return false }, false)
	require.Equal(t, "NO_ELIGIBLE_API_KEY_GROUP", infraerrors.Reason(err))
}

func TestMultiGroupRuntimeSubscriptionFailureCannotAuthorizeOrHide(t *testing.T) {
	svc, key, _ := runtimeGroupFixture()
	groups := svc.groupRepo.(routeGroupRepo)
	groups.groups[1].Status = StatusDisabled
	groups.groups[2].SubscriptionType = SubscriptionTypeSubscription
	svc.userSubRepo = routeGroupSubscriptions{err: errors.New("db unavailable")}
	_, err := svc.SelectRequestGroup(context.Background(), key, nil, "token", nil, nil, false)
	require.ErrorContains(t, err, "db unavailable")
	svc.userSubRepo = routeGroupSubscriptions{sub: &UserSubscription{Status: StatusActive, ExpiresAt: time.Now().Add(time.Hour)}}
	selected, err := svc.SelectRequestGroup(context.Background(), key, nil, "token", nil, nil, false)
	require.NoError(t, err)
	require.EqualValues(t, 2, *selected.GroupID)
}

func TestMultiGroupRuntimeConstraintCopiesAndFilters(t *testing.T) {
	id := int64(2)
	ctx := WithAPIKeyGroupConstraint(context.Background(), &APIKey{GroupID: &id})
	accounts := []Account{{ID: 1, GroupIDs: []int64{1}}, {ID: 2, GroupIDs: []int64{2}}}
	got := filterAPIKeyGroupAccounts(ctx, accounts)
	require.Len(t, got, 1)
	require.EqualValues(t, 2, got[0].ID)
	require.Len(t, accounts, 2)
	require.False(t, accountAllowedByAPIKeyGroup(ctx, &accounts[0]))
}
