//go:build integration

package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func apiKeyGroupsPostgresFixture(t *testing.T) (*apiKeyRepository, *service.APIKey, []int64) {
	t.Helper()
	client := integrationEntClient
	user := mustCreateUser(t, client, &service.User{Email: fmt.Sprintf("multigroup-%d@example.com", time.Now().UnixNano())})
	ids := make([]int64, 4)
	for i := range ids {
		ids[i] = mustCreateGroup(t, client, &service.Group{
			Name: fmt.Sprintf("multigroup-%d-%d", user.ID, i), Platform: service.PlatformOpenAI,
		}).ID
	}
	key := &service.APIKey{UserID: user.ID, Key: fmt.Sprintf("sk-multigroup-%d", user.ID), Name: "before",
		Status: service.StatusActive, GroupID: &ids[0], GroupIDs: []int64{ids[0], ids[1]}, Quota: 100}
	t.Cleanup(func() {
		_, err := integrationDB.ExecContext(context.Background(), "DELETE FROM users WHERE id = $1", user.ID)
		require.NoError(t, err)
		for _, id := range ids {
			_, err = integrationDB.ExecContext(context.Background(), "DELETE FROM groups WHERE id = $1", id)
			require.NoError(t, err)
		}
	})
	return newAPIKeyRepositoryWithSQL(client, integrationDB), key, ids
}

func TestAPIKeyGroupsPostgresReadFilterAndInvalidation(t *testing.T) {
	repo, key, ids := apiKeyGroupsPostgresFixture(t)
	ctx := context.Background()
	require.NoError(t, repo.Create(ctx, key))
	got, err := repo.GetByKeyForAuth(ctx, key.Key)
	require.NoError(t, err)
	require.Equal(t, key.GroupIDs, got.GroupIDs)
	page, info, err := repo.ListByGroupID(ctx, ids[1], pagination.PaginationParams{Page: 1, PageSize: 5})
	require.NoError(t, err)
	require.EqualValues(t, 1, info.Total)
	require.Equal(t, key.GroupIDs, page[0].GroupIDs)
	_, err = integrationDB.ExecContext(ctx, `DELETE FROM auth_cache_invalidation_outbox
		WHERE cache_key = encode(sha256(convert_to($1, 'UTF8')), 'hex')`, key.Key)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, "UPDATE groups SET status = $1 WHERE id = $2", service.StatusDisabled, ids[1])
	require.NoError(t, err)
	var outbox int
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM auth_cache_invalidation_outbox
		WHERE cache_key = encode(sha256(convert_to($1, 'UTF8')), 'hex')`, key.Key).Scan(&outbox))
	require.Positive(t, outbox, "extra group edit invalidates persisted auth cache")
}

func TestAPIKeyGroupsPostgresLegacyEditWaitsAndKeepsCurrentExtras(t *testing.T) {
	repo, key, ids := apiKeyGroupsPostgresFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	require.NoError(t, repo.Create(ctx, key))
	stale, err := repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	tx, err := integrationEntClient.Tx(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	key.GroupIDs = []int64{ids[0], ids[2]}
	require.NoError(t, repo.Update(dbent.NewTxContext(ctx, tx), key, service.APIKeyUpdateFields{GroupIDs: true}))
	done, started := make(chan error, 1), make(chan struct{})
	stale.GroupID = &ids[3]
	go func() {
		close(started)
		done <- repo.Update(ctx, stale, service.APIKeyUpdateFields{GroupID: true})
	}()
	<-started
	select {
	case err := <-done:
		t.Fatalf("legacy update passed uncommitted parent lock: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	require.NoError(t, tx.Commit())
	require.NoError(t, <-done)
	got, err := repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	require.Equal(t, []int64{ids[3], ids[2]}, got.GroupIDs)
}

func TestAPIKeyGroupsPostgresFKFailureRollsBackParentAndLinks(t *testing.T) {
	repo, key, ids := apiKeyGroupsPostgresFixture(t)
	ctx := context.Background()
	function, trigger := fmt.Sprintf("fail_multigroup_%d", key.UserID), fmt.Sprintf("trg_fail_multigroup_%d", key.UserID)
	_, err := integrationDB.ExecContext(ctx, fmt.Sprintf(`CREATE FUNCTION %s() RETURNS TRIGGER LANGUAGE plpgsql AS $$
		BEGIN IF NEW.group_id = %d THEN NEW.group_id := 9223372036854775806; END IF; RETURN NEW; END $$;
		CREATE TRIGGER %s BEFORE INSERT ON api_key_groups FOR EACH ROW EXECUTE FUNCTION %s()`, function, ids[1], trigger, function))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := integrationDB.ExecContext(ctx, fmt.Sprintf("DROP TRIGGER IF EXISTS %s ON api_key_groups; DROP FUNCTION IF EXISTS %s()", trigger, function))
		require.NoError(t, err)
	})
	err = repo.Create(ctx, key)
	require.ErrorContains(t, err, "foreign key constraint")
	var count int
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM api_keys WHERE key = $1", key.Key).Scan(&count))
	require.Zero(t, count)
	_, err = integrationDB.ExecContext(ctx, fmt.Sprintf("DROP TRIGGER %s ON api_key_groups", trigger))
	require.NoError(t, err)
	require.NoError(t, repo.Create(ctx, key))
	key.Name, key.GroupIDs = "must-rollback", []int64{ids[0], ids[1], ids[2]}
	_, err = integrationDB.ExecContext(ctx, fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON api_key_groups
		FOR EACH ROW EXECUTE FUNCTION %s()`, trigger, function))
	require.NoError(t, err)
	err = repo.Update(ctx, key, service.APIKeyUpdateFields{Name: true, GroupIDs: true})
	require.ErrorContains(t, err, "foreign key constraint")
	got, err := repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	require.Equal(t, "before", got.Name)
	require.Equal(t, []int64{ids[0], ids[1]}, got.GroupIDs)
}

func TestAPIKeyGroupsPostgresGroupCascadeClearsWholePrimary(t *testing.T) {
	repo, key, ids := apiKeyGroupsPostgresFixture(t)
	ctx := context.Background()
	require.NoError(t, repo.Create(ctx, key))
	groups := NewGroupRepository(integrationEntClient, integrationDB)
	_, err := groups.DeleteCascade(ctx, ids[0])
	require.NoError(t, err)
	got, err := repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	require.Nil(t, got.GroupID)
	require.Empty(t, got.GroupIDs)
	var links int
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM api_key_groups WHERE api_key_id = $1", key.ID).Scan(&links))
	require.Zero(t, links)
}

func TestAPIKeyGroupsPostgresNoExpansionChecksLockedCurrentBindings(t *testing.T) {
	repo, key, ids := apiKeyGroupsPostgresFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	require.NoError(t, repo.Create(ctx, key))
	stale, err := repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	tx, err := integrationEntClient.Tx(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	key.GroupIDs = []int64{ids[0]}
	require.NoError(t, repo.Update(dbent.NewTxContext(ctx, tx), key, service.APIKeyUpdateFields{GroupIDs: true}))
	done := make(chan error, 1)
	stale.Name = "must-not-write"
	go func() {
		done <- repo.Update(ctx, stale, service.APIKeyUpdateFields{Name: true, GroupIDs: true, GroupIDsNoExpansion: true})
	}()
	select {
	case err := <-done:
		t.Fatalf("collection edit passed uncommitted parent lock: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	require.NoError(t, tx.Commit())
	require.ErrorContains(t, <-done, "groups changed")
	got, err := repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	require.Equal(t, "before", got.Name)
	require.Equal(t, []int64{ids[0]}, got.GroupIDs)
}
