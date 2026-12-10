//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type keyGroupManagementRepo struct {
	APIKeyRepository
	key    *APIKey
	fields APIKeyUpdateFields
	writes int
}

func keyGroupManagementPtr[T any](v T) *T { return &v }

func (r *keyGroupManagementRepo) GetByID(context.Context, int64) (*APIKey, error) {
	key := *r.key
	key.GroupIDs = r.key.ConfiguredGroupIDs()
	return &key, nil
}

func (r *keyGroupManagementRepo) Create(_ context.Context, key *APIKey) error {
	key.ID = 1
	r.key, r.writes = key, r.writes+1
	return nil
}

func (r *keyGroupManagementRepo) Update(_ context.Context, key *APIKey, fields APIKeyUpdateFields) error {
	r.key, r.fields, r.writes = key, fields, r.writes+1
	return nil
}

type keyGroupManagementGroups struct {
	GroupRepository
	groups map[int64]*Group
}

func (r keyGroupManagementGroups) GetByID(_ context.Context, id int64) (*Group, error) {
	if group := r.groups[id]; group != nil {
		return group, nil
	}
	return nil, ErrGroupNotFound
}

type keyGroupManagementSubscriptions struct {
	UserSubscriptionRepository
}

func (keyGroupManagementSubscriptions) GetActiveByUserIDAndGroupID(context.Context, int64, int64) (*UserSubscription, error) {
	return nil, ErrSubscriptionNotFound
}

func keyGroupManagementService(enabled bool) (*APIKeyService, *keyGroupManagementRepo) {
	primary := int64(1)
	repo := &keyGroupManagementRepo{key: &APIKey{ID: 1, UserID: 7, Key: "test-group-management", GroupID: &primary, GroupIDs: []int64{1, 2, 3}}}
	svc := &APIKeyService{
		apiKeyRepo: repo,
		userRepo:   &visibilityUserRepo{user: &User{ID: 7, Status: StatusActive}},
		groupRepo: keyGroupManagementGroups{groups: map[int64]*Group{
			1: {ID: 1, Status: StatusActive}, 2: {ID: 2, Status: StatusActive},
			3: {ID: 3, Status: StatusActive}, 4: {ID: 4, Status: StatusActive},
			5: {ID: 5, Status: StatusActive, IsExclusive: true},
			6: {ID: 6, Status: StatusDisabled},
			7: {ID: 7, Status: StatusActive, SubscriptionType: SubscriptionTypeSubscription},
			8: {ID: 8, Status: StatusActive, ExclusiveOwnerUserID: keyGroupManagementPtr(int64(99))},
		}},
		userSubRepo: keyGroupManagementSubscriptions{},
		cfg:         &config.Config{},
		groupPolicy: func(context.Context) (bool, error) { return enabled, nil },
	}
	return svc, repo
}

func TestAPIKeyGroupManagementNormalize(t *testing.T) {
	primary := int64(7)
	for _, ids := range [][]int64{nil, {7}, {7, 8}} {
		got, err := normalizeAPIKeyGroupIDs(&primary, ids)
		require.NoError(t, err)
		require.Equal(t, primary, got[0])
	}
	for _, ids := range [][]int64{{}, {8, 7}, {7, 7}, {7, 0}, {7, -1}} {
		_, err := normalizeAPIKeyGroupIDs(&primary, ids)
		require.Error(t, err)
	}
	ids := make([]int64, 20)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	_, err := normalizeAPIKeyGroupIDs(nil, ids)
	require.NoError(t, err)
	_, err = normalizeAPIKeyGroupIDs(nil, append(ids, 21))
	require.Error(t, err)
	got, err := normalizeAPIKeyGroupIDs(nil, []int64{})
	require.NoError(t, err)
	require.Empty(t, got)
}

func TestAPIKeyGroupManagementCreateAndPermissions(t *testing.T) {
	for _, tc := range []struct {
		name    string
		ids     []int64
		enabled bool
		wantErr bool
	}{
		{"legacy single", []int64{1}, false, false},
		{"multi enabled", []int64{1, 2}, true, false},
		{"multi disabled", []int64{1, 2}, false, true},
		{"exclusive denied", []int64{1, 5}, true, true},
		{"inactive denied", []int64{1, 6}, true, true},
		{"subscription denied", []int64{1, 7}, true, true},
		{"private owner denied", []int64{1, 8}, true, true},
		{"missing denied", []int64{1, 999}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo := keyGroupManagementService(tc.enabled)
			key, err := svc.Create(context.Background(), 7, CreateAPIKeyRequest{Name: "new", GroupIDs: tc.ids})
			if tc.wantErr {
				require.Error(t, err)
				require.Zero(t, repo.writes)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.ids, key.ConfiguredGroupIDs())
			require.Equal(t, tc.ids[0], *key.GroupID)
			key.GroupIDs[0] = 9
			require.Equal(t, int64(1), tc.ids[0], "request slices must not become mutable service state")
		})
	}
}

func TestAPIKeyGroupManagementUpdateCompatibility(t *testing.T) {
	primary, replacement := int64(1), int64(4)
	for _, tc := range []struct {
		name string
		req  UpdateAPIKeyRequest
		want []int64
		mask APIKeyUpdateFields
	}{
		{"echo primary preserves extras", UpdateAPIKeyRequest{GroupID: &primary}, []int64{1, 2, 3}, APIKeyUpdateFields{}},
		{"legacy change preserves extras", UpdateAPIKeyRequest{GroupID: &replacement}, []int64{4, 2, 3}, APIKeyUpdateFields{GroupID: true}},
		{"explicit replacement", UpdateAPIKeyRequest{GroupIDs: &[]int64{2, 1}}, []int64{2, 1}, APIKeyUpdateFields{GroupID: true, GroupIDs: true, GroupIDsNoExpansion: true}},
		{"explicit clear", UpdateAPIKeyRequest{GroupIDs: &[]int64{}}, []int64{}, APIKeyUpdateFields{GroupID: true, GroupIDs: true}},
		{"rename preserves extras", UpdateAPIKeyRequest{Name: keyGroupManagementPtr("name")}, []int64{1, 2, 3}, APIKeyUpdateFields{Name: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo := keyGroupManagementService(false)
			got, err := svc.Update(context.Background(), 1, 7, tc.req)
			require.NoError(t, err)
			require.Equal(t, tc.want, got.ConfiguredGroupIDs())
			require.Equal(t, tc.mask, repo.fields)
		})
	}
}

func TestAPIKeyGroupManagementUpdateRefusesDisabledExpansionAndWrongOwner(t *testing.T) {
	svc, repo := keyGroupManagementService(false)
	_, err := svc.Update(context.Background(), 1, 99, UpdateAPIKeyRequest{GroupIDs: &[]int64{1, 2, 4}})
	require.ErrorIs(t, err, ErrInsufficientPerms)
	require.Zero(t, repo.writes)
	_, err = svc.Update(context.Background(), 1, 7, UpdateAPIKeyRequest{GroupIDs: &[]int64{1, 2, 4}})
	require.ErrorIs(t, err, ErrAPIKeyMultiGroupDisabled)
	require.Zero(t, repo.writes)
	svc.groupPolicy = func(context.Context) (bool, error) { return false, errors.New("settings unavailable") }
	_, err = svc.Update(context.Background(), 1, 7, UpdateAPIKeyRequest{GroupIDs: &[]int64{1, 2, 4}})
	require.ErrorContains(t, err, "settings unavailable")
	require.Zero(t, repo.writes)
	_, err = svc.Update(context.Background(), 1, 7, UpdateAPIKeyRequest{GroupIDs: &[]int64{1, 2}})
	require.NoError(t, err, "removing a saved additional group does not authorize another group")
	require.True(t, repo.fields.GroupIDsNoExpansion, "a stale save must be checked against the current locked binding")
}

func TestAPIKeyAuthGroupIDsSnapshotIsolation(t *testing.T) {
	primary := int64(1)
	svc := &APIKeyService{}
	key := &APIKey{ID: 1, UserID: 7, GroupID: &primary, GroupIDs: []int64{1, 2}, User: &User{ID: 7}}
	snapshot := svc.snapshotFromAPIKey(context.Background(), key)
	key.GroupIDs[1] = 99
	require.Equal(t, []int64{1, 2}, snapshot.GroupIDs)
	raw, err := json.Marshal(APIKeyAuthCacheEntry{Snapshot: snapshot})
	require.NoError(t, err)
	var entry APIKeyAuthCacheEntry
	require.NoError(t, json.Unmarshal(raw, &entry))
	first, used, err := svc.applyAuthCacheEntry("first", &entry)
	require.NoError(t, err)
	require.True(t, used)
	second, used, err := svc.applyAuthCacheEntry("second", &entry)
	require.NoError(t, err)
	require.True(t, used)
	first.GroupIDs[1] = 88
	*first.GroupID = 42
	require.Equal(t, []int64{1, 2}, second.GroupIDs)
	require.Equal(t, int64(1), *second.GroupID)
	require.Equal(t, int64(1), *snapshot.GroupID)
	require.Equal(t, []int64{1, 2}, snapshot.GroupIDs)
	ids := second.ConfiguredGroupIDs()
	ids[0] = 3
	require.Equal(t, int64(1), second.GroupIDs[0])
	_, used, err = svc.applyAuthCacheEntry("old", &APIKeyAuthCacheEntry{Snapshot: &APIKeyAuthSnapshot{Version: 32}})
	require.NoError(t, err)
	require.False(t, used)
}
