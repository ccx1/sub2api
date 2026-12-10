package repository

import (
	"context"
	"fmt"
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/apikey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func apiKeyGroupsFixture(t *testing.T) (*apiKeyRepository, *dbent.Client, *service.APIKey, []int64) {
	t.Helper()
	repo, client := newAPIKeyRepoSQLite(t)
	ctx := context.Background()
	user := mustCreateAPIKeyRepoUser(t, ctx, client, "multigroup-"+t.Name()+"@example.com")
	ids := make([]int64, 4)
	for i := range ids {
		group, err := client.Group.Create().SetName(fmt.Sprintf("%s-%d", t.Name(), i)).Save(ctx)
		require.NoError(t, err)
		ids[i] = group.ID
	}
	key := &service.APIKey{UserID: user.ID, GroupID: &ids[0], GroupIDs: []int64{ids[0], ids[1]},
		Key: "sk-" + t.Name(), Name: "original", Status: service.StatusActive, Quota: 100}
	return repo, client, key, ids
}

func TestAPIKeyGroupsSQLiteReadAndFilterParity(t *testing.T) {
	repo, _, key, ids := apiKeyGroupsFixture(t)
	ctx := context.Background()
	require.NoError(t, repo.Create(ctx, key))
	for _, read := range []func() (*service.APIKey, error){
		func() (*service.APIKey, error) { return repo.GetByID(ctx, key.ID) },
		func() (*service.APIKey, error) { return repo.GetByKey(ctx, key.Key) },
		func() (*service.APIKey, error) { return repo.GetByKeyForAuth(ctx, key.Key) },
	} {
		got, err := read()
		require.NoError(t, err)
		require.Equal(t, key.GroupIDs, got.GroupIDs)
	}
	page := pagination.PaginationParams{Page: 1, PageSize: 10}
	listed, count, err := repo.ListByUserID(ctx, key.UserID, page, service.APIKeyListFilters{GroupID: &ids[1]})
	require.NoError(t, err)
	require.EqualValues(t, 1, count.Total)
	require.Equal(t, key.GroupIDs, listed[0].GroupIDs)
	all, err := repo.ListAllByUserID(ctx, key.UserID, service.APIKeyListFilters{})
	require.NoError(t, err)
	require.Equal(t, key.GroupIDs, all[0].GroupIDs)
	byGroup, _, err := repo.ListByGroupID(ctx, ids[1], page)
	require.NoError(t, err)
	require.Equal(t, key.GroupIDs, byGroup[0].GroupIDs)
	n, err := repo.CountByGroupID(ctx, ids[1])
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	keys, err := repo.ListKeysByGroupID(ctx, ids[1])
	require.NoError(t, err)
	require.Equal(t, []string{key.Key}, keys)
	search, err := repo.SearchAPIKeys(ctx, key.UserID, "original", 5)
	require.NoError(t, err)
	require.Equal(t, key.GroupIDs, search[0].GroupIDs)
}

func TestAPIKeyGroupsSQLiteCreateAndEditRollback(t *testing.T) {
	repo, client, key, ids := apiKeyGroupsFixture(t)
	ctx := context.Background()
	_, err := client.ExecContext(ctx, fmt.Sprintf(`CREATE TRIGGER reject_api_key_extra BEFORE INSERT ON api_key_groups
		WHEN NEW.group_id = %d BEGIN SELECT RAISE(ABORT, 'forced extra failure'); END`, ids[1]))
	require.NoError(t, err)
	require.Error(t, repo.Create(ctx, key))
	n, err := client.APIKey.Query().Where(apikey.KeyEQ(key.Key)).Count(ctx)
	require.NoError(t, err)
	require.Zero(t, n, "parent insert rolls back with extra binding failure")
	_, err = client.ExecContext(ctx, "DROP TRIGGER reject_api_key_extra")
	require.NoError(t, err)
	require.NoError(t, repo.Create(ctx, key))
	_, err = client.ExecContext(ctx, fmt.Sprintf(`CREATE TRIGGER reject_api_key_update_extra BEFORE INSERT ON api_key_groups
		WHEN NEW.group_id = %d BEGIN SELECT RAISE(ABORT, 'forced edit failure'); END`, ids[2]))
	require.NoError(t, err)
	key.Name, key.GroupIDs = "changed", []int64{ids[0], ids[2]}
	require.Error(t, repo.Update(ctx, key, service.APIKeyUpdateFields{Name: true, GroupIDs: true}))
	got, err := repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	require.Equal(t, "original", got.Name)
	require.Equal(t, []int64{ids[0], ids[1]}, got.GroupIDs)
}

func TestAPIKeyGroupsSQLiteLegacyEditKeepsLatestExtrasAndUsage(t *testing.T) {
	repo, client, key, ids := apiKeyGroupsFixture(t)
	ctx := context.Background()
	require.NoError(t, repo.Create(ctx, key))
	stale, err := repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	key.GroupIDs = []int64{ids[0], ids[2]}
	require.NoError(t, repo.Update(ctx, key, service.APIKeyUpdateFields{GroupIDs: true}))
	_, err = repo.IncrementQuotaUsed(ctx, key.ID, 27)
	require.NoError(t, err)
	_, err = client.APIKey.UpdateOneID(key.ID).AddUsage5h(12).AddUsage1d(12).AddUsage7d(12).Save(ctx)
	require.NoError(t, err)
	stale.Name, stale.GroupID = "legacy", &ids[3]
	require.NoError(t, repo.Update(ctx, stale, service.APIKeyUpdateFields{Name: true, GroupID: true}))
	require.Equal(t, []int64{ids[3], ids[2]}, stale.GroupIDs, "latest extra is read under parent lock")
	stale.GroupIDs = []int64{ids[3], ids[1]}
	require.NoError(t, repo.Update(ctx, stale, service.APIKeyUpdateFields{Name: true}))
	got, err := repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	require.Equal(t, []int64{ids[3], ids[2]}, got.GroupIDs)
	require.InDelta(t, 27, got.QuotaUsed, 1e-9)
	require.InDelta(t, 12, got.Usage5h, 1e-9)
}

func TestAPIKeyGroupsSQLiteClearAndReplaceBindings(t *testing.T) {
	repo, _, key, ids := apiKeyGroupsFixture(t)
	ctx := context.Background()
	key.GroupIDs = []int64{ids[0], ids[1], ids[2]}
	require.NoError(t, repo.Create(ctx, key))
	n, err := repo.UpdateGroupIDByUserAndGroup(ctx, key.UserID, ids[1], ids[2])
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	got, err := repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	require.Equal(t, []int64{ids[0], ids[2]}, got.GroupIDs)
	_, err = repo.ClearGroupIDByGroupID(ctx, ids[2])
	require.NoError(t, err)
	got, err = repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	require.Equal(t, []int64{ids[0]}, got.GroupIDs)
	got.GroupIDs = []int64{ids[0], ids[3]}
	require.NoError(t, repo.Update(ctx, got, service.APIKeyUpdateFields{GroupIDs: true}))
	n, err = repo.ClearGroupIDByGroupID(ctx, ids[0])
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	got, err = repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	require.Nil(t, got.GroupID)
	require.Empty(t, got.GroupIDs, "primary deletion must not elevate an extra")
}

func TestAPIKeyGroupsSQLiteNoExpansionRejectsRevokedStaleBinding(t *testing.T) {
	repo, _, key, ids := apiKeyGroupsFixture(t)
	ctx := context.Background()
	require.NoError(t, repo.Create(ctx, key))
	stale, err := repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	key.GroupIDs = []int64{ids[0]}
	require.NoError(t, repo.Update(ctx, key, service.APIKeyUpdateFields{GroupIDs: true}))
	stale.Name = "must-not-write"
	err = repo.Update(ctx, stale, service.APIKeyUpdateFields{Name: true, GroupIDs: true, GroupIDsNoExpansion: true})
	require.ErrorContains(t, err, "groups changed")
	got, err := repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	require.Equal(t, "original", got.Name)
	require.Equal(t, []int64{ids[0]}, got.GroupIDs)
	got.GroupIDs = []int64{}
	got.GroupID = nil
	require.NoError(t, repo.Update(ctx, got, service.APIKeyUpdateFields{GroupIDs: true, GroupIDsNoExpansion: true}))
}
