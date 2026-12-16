//go:build unit

package repository

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyAccountPolicyMigrationPreservesExistingUsage(t *testing.T) {
	db, _ := remainingPostgresDB(t)
	_, err := db.Exec(`CREATE TABLE api_keys(id BIGSERIAL PRIMARY KEY, quota_used NUMERIC NOT NULL DEFAULT 0)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO api_keys(quota_used) VALUES (8.25)`)
	require.NoError(t, err)
	source, err := os.ReadFile(filepath.Join("..", "..", "migrations", "345_api_key_allowed_account_ids.sql"))
	require.NoError(t, err)
	for range 2 {
		_, err = db.Exec(string(source))
		require.NoError(t, err)
	}
	var usage float64
	var ids string
	require.NoError(t, db.QueryRow(`SELECT quota_used,allowed_account_ids::text FROM api_keys`).Scan(&usage, &ids))
	require.Equal(t, 8.25, usage)
	require.Equal(t, "[]", ids)
}

func TestAPIKeyAccountPolicyPostgresMasksAuthReadAndClear(t *testing.T) {
	db, client := remainingPostgresDB(t)
	ctx := context.Background()
	require.NoError(t, client.Schema.Create(ctx))
	groupsSource, err := os.ReadFile(filepath.Join("..", "..", "migrations", "338_api_key_groups.sql"))
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, string(groupsSource))
	require.NoError(t, err)
	user, err := client.User.Create().SetEmail("account-policy-fixture@example.invalid").SetPasswordHash("synthetic").Save(ctx)
	require.NoError(t, err)
	repo := newAPIKeyRepositoryWithSQL(client, db)
	key := &service.APIKey{UserID: user.ID, Key: "synthetic-policy-key", Name: "fixture", Status: service.StatusActive}
	require.NoError(t, repo.Create(ctx, key))
	_, err = db.Exec(`UPDATE api_keys SET quota_used=8.25,usage_5h=3.5 WHERE id=$1`, key.ID)
	require.NoError(t, err)
	key.AllowedAccountIDs = []int64{99, 7}
	require.NoError(t, repo.Update(ctx, key, service.APIKeyUpdateFields{AllowedAccountIDs: true}))
	got, err := repo.GetByKeyForAuth(ctx, key.Key)
	require.NoError(t, err)
	require.Equal(t, []int64{99, 7}, got.AllowedAccountIDs)
	require.Equal(t, 8.25, got.QuotaUsed)
	// 鉴权投影不读取窗口用量，直接核对数据库，避免把最小投影误作数据丢失。
	var persistedUsage float64
	require.NoError(t, db.QueryRow(`SELECT usage_5h FROM api_keys WHERE id=$1`, key.ID).Scan(&persistedUsage))
	require.Equal(t, 3.5, persistedUsage)
	key.Name = "renamed"
	key.AllowedAccountIDs = nil
	require.NoError(t, repo.Update(ctx, key, service.APIKeyUpdateFields{Name: true}))
	got, err = repo.GetByID(ctx, key.ID)
	require.NoError(t, err)
	require.Equal(t, []int64{99, 7}, got.AllowedAccountIDs)
	require.NoError(t, repo.Update(ctx, key, service.APIKeyUpdateFields{AllowedAccountIDs: true}))
	got, err = repo.GetByKeyForAuth(ctx, key.Key)
	require.NoError(t, err)
	require.Empty(t, got.AllowedAccountIDs)
	require.Equal(t, 8.25, got.QuotaUsed)
}
