//go:build integration

package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type extraGroupPermissionFixture struct {
	ctx   context.Context
	userA int64
	userB int64
	ids   []int64
	keys  []*service.APIKey
}

func extraGroupPermissions(t *testing.T) *extraGroupPermissionFixture {
	t.Helper()
	repo, key, ids := apiKeyGroupsPostgresFixture(t)
	ctx := context.Background()
	other := mustCreateUser(t, integrationEntClient, &service.User{Email: fmt.Sprintf("extra-permission-%d@example.com", time.Now().UnixNano())})
	t.Cleanup(func() {
		_, err := integrationDB.ExecContext(ctx, "DELETE FROM users WHERE id = $1", other.ID)
		require.NoError(t, err)
	})
	f := &extraGroupPermissionFixture{ctx: ctx, userA: key.UserID, userB: other.ID, ids: ids}
	for i, owner := range []int64{key.UserID, key.UserID, other.ID, other.ID} {
		group := ids[1+i%2]
		candidate := &service.APIKey{UserID: owner, GroupID: &ids[0], GroupIDs: []int64{ids[0], group},
			Key: fmt.Sprintf("sk-extra-permission-%d-%d", key.UserID, i), Name: "unchanged", Status: service.StatusActive}
		require.NoError(t, repo.Create(ctx, candidate))
		f.keys = append(f.keys, candidate)
	}
	f.clear(t)
	t.Cleanup(func() { f.clear(t) })
	return f
}

func permissionCacheKey(key *service.APIKey) string {
	digest := sha256.Sum256([]byte(key.Key))
	return hex.EncodeToString(digest[:])
}

func (f *extraGroupPermissionFixture) clear(t *testing.T) {
	t.Helper()
	for _, key := range f.keys {
		_, err := integrationDB.ExecContext(f.ctx, "DELETE FROM auth_cache_invalidation_outbox WHERE cache_key = $1", permissionCacheKey(key))
		require.NoError(t, err)
	}
}

func (f *extraGroupPermissionFixture) assertInvalidated(t *testing.T, expected ...int) {
	t.Helper()
	for i, key := range f.keys {
		var count int
		require.NoError(t, integrationDB.QueryRowContext(f.ctx,
			"SELECT COUNT(*) FROM auth_cache_invalidation_outbox WHERE cache_key = $1", permissionCacheKey(key)).Scan(&count))
		want := false
		for _, index := range expected {
			want = want || index == i
		}
		require.Equal(t, want, count > 0, "key index %d", i)
		var name string
		var primary int64
		require.NoError(t, integrationDB.QueryRowContext(f.ctx, "SELECT name, group_id FROM api_keys WHERE id = $1", key.ID).Scan(&name, &primary))
		require.Equal(t, "unchanged", name)
		require.Equal(t, f.ids[0], primary)
		var stored string
		if count > 0 {
			require.NoError(t, integrationDB.QueryRowContext(f.ctx,
				"SELECT cache_key FROM auth_cache_invalidation_outbox WHERE cache_key = $1 LIMIT 1", permissionCacheKey(key)).Scan(&stored))
			require.Equal(t, permissionCacheKey(key), stored)
			require.NotContains(t, stored, key.Key)
		}
	}
}

func TestAPIKeyExtraGroupPermissionsAllowedInsertDeleteAndIdentityUpdate(t *testing.T) {
	f := extraGroupPermissions(t)
	_, err := integrationDB.ExecContext(f.ctx, "INSERT INTO user_allowed_groups(user_id, group_id) VALUES ($1, $2)", f.userA, f.ids[1])
	require.NoError(t, err)
	f.assertInvalidated(t, 0)
	f.clear(t)
	_, err = integrationDB.ExecContext(f.ctx, "UPDATE user_allowed_groups SET user_id = $1, group_id = $2 WHERE user_id = $3 AND group_id = $4", f.userB, f.ids[2], f.userA, f.ids[1])
	require.NoError(t, err)
	f.assertInvalidated(t, 0, 3)
	f.clear(t)
	_, err = integrationDB.ExecContext(f.ctx, "UPDATE user_allowed_groups SET group_id = group_id WHERE user_id = $1 AND group_id = $2", f.userB, f.ids[2])
	require.NoError(t, err)
	f.assertInvalidated(t)
	_, err = integrationDB.ExecContext(f.ctx, "DELETE FROM user_allowed_groups WHERE user_id = $1 AND group_id = $2", f.userB, f.ids[2])
	require.NoError(t, err)
	f.assertInvalidated(t, 3)
}

func TestAPIKeyExtraGroupPermissionsRateRPMDeniedAndIdentityUpdate(t *testing.T) {
	f := extraGroupPermissions(t)
	_, err := integrationDB.ExecContext(f.ctx, "INSERT INTO user_group_rate_multipliers(user_id, group_id, rate_multiplier) VALUES ($1, $2, 0.5)", f.userA, f.ids[1])
	require.NoError(t, err)
	f.assertInvalidated(t, 0)
	for _, update := range []string{
		"rate_multiplier = 0.25", "rpm_override = 4", "denied_models = '[\"gpt-denied\"]'::jsonb",
	} {
		f.clear(t)
		_, err = integrationDB.ExecContext(f.ctx, "UPDATE user_group_rate_multipliers SET "+update+" WHERE user_id = $1 AND group_id = $2", f.userA, f.ids[1])
		require.NoError(t, err)
		f.assertInvalidated(t, 0)
	}
	f.clear(t)
	_, err = integrationDB.ExecContext(f.ctx, "UPDATE user_group_rate_multipliers SET updated_at = NOW() WHERE user_id = $1 AND group_id = $2", f.userA, f.ids[1])
	require.NoError(t, err)
	f.assertInvalidated(t)
	_, err = integrationDB.ExecContext(f.ctx, "UPDATE user_group_rate_multipliers SET user_id = $1, group_id = $2 WHERE user_id = $3 AND group_id = $4", f.userB, f.ids[2], f.userA, f.ids[1])
	require.NoError(t, err)
	f.assertInvalidated(t, 0, 3)
	f.clear(t)
	_, err = integrationDB.ExecContext(f.ctx, "DELETE FROM user_group_rate_multipliers WHERE user_id = $1 AND group_id = $2", f.userB, f.ids[2])
	require.NoError(t, err)
	f.assertInvalidated(t, 3)
}

func TestAPIKeyExtraGroupPermissionsOutboxRollsBackWithMutation(t *testing.T) {
	f := extraGroupPermissions(t)
	tx, err := integrationDB.BeginTx(f.ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(f.ctx, "INSERT INTO user_allowed_groups(user_id, group_id) VALUES ($1, $2)", f.userA, f.ids[1])
	require.NoError(t, err)
	_, err = tx.ExecContext(f.ctx, "INSERT INTO user_group_rate_multipliers(user_id, group_id, denied_models) VALUES ($1, $2, '[\"gpt-denied\"]')", f.userA, f.ids[1])
	require.NoError(t, err)
	var count int
	require.NoError(t, tx.QueryRowContext(f.ctx, "SELECT COUNT(*) FROM auth_cache_invalidation_outbox WHERE cache_key = $1", permissionCacheKey(f.keys[0])).Scan(&count))
	require.Equal(t, 2, count)
	require.NoError(t, tx.Rollback())
	f.assertInvalidated(t)
	err = integrationDB.QueryRowContext(f.ctx, "SELECT user_id FROM user_allowed_groups WHERE user_id = $1 AND group_id = $2", f.userA, f.ids[1]).Scan(&count)
	require.ErrorIs(t, err, sql.ErrNoRows)
}
