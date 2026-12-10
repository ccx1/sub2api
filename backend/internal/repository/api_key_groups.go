package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/apikey"
	"github.com/Wei-Shaw/sub2api/ent/predicate"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func apiKeyInGroup(id int64) predicate.APIKey {
	return func(s *entsql.Selector) {
		links := entsql.Table("api_key_groups")
		s.Where(entsql.Or(entsql.EQ(s.C(apikey.FieldGroupID), id),
			entsql.In(s.C(apikey.FieldID), entsql.Select(links.C("api_key_id")).From(links).Where(entsql.EQ(links.C("group_id"), id)))))
	}
}

// 批量回填附加组，主组始终位于首项；软删除分组不进入鉴权配置。
func (r *apiKeyRepository) attachGroupIDs(ctx context.Context, keys []service.APIKey) error {
	if len(keys) == 0 {
		return nil
	}
	args, placeholders := make([]any, len(keys)), make([]string, len(keys))
	index := make(map[int64]int, len(keys))
	for i := range keys {
		args[i], placeholders[i], index[keys[i].ID] = keys[i].ID, fmt.Sprintf("$%d", i+1), i
		keys[i].GroupIDs = []int64{}
		if keys[i].GroupID != nil {
			keys[i].GroupIDs = []int64{*keys[i].GroupID}
		}
	}
	rows, err := clientFromContext(ctx, r.client).QueryContext(ctx,
		`SELECT b.api_key_id, b.group_id FROM api_key_groups b
		JOIN groups g ON g.id = b.group_id AND g.deleted_at IS NULL
		WHERE b.api_key_id IN (`+strings.Join(placeholders, ",")+`) ORDER BY b.group_id`, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var keyID, groupID int64
		if err := rows.Scan(&keyID, &groupID); err != nil {
			return err
		}
		if i, ok := index[keyID]; ok && keys[i].GroupID != nil && *keys[i].GroupID != groupID {
			keys[i].GroupIDs = append(keys[i].GroupIDs, groupID)
		}
	}
	return rows.Err()
}
func (r *apiKeyRepository) entityWithGroupIDs(ctx context.Context, entity *dbent.APIKey) (*service.APIKey, error) {
	keys := []service.APIKey{*apiKeyEntityToService(entity)}
	if err := r.attachGroupIDs(ctx, keys); err != nil {
		return nil, err
	}
	return &keys[0], nil
}
func (r *apiKeyRepository) withGroupTransaction(ctx context.Context, mutate func(context.Context) error) error {
	if dbent.TxFromContext(ctx) != nil {
		return mutate(ctx)
	}
	tx, err := r.client.Tx(ctx)
	if errors.Is(err, dbent.ErrTxStarted) {
		return mutate(ctx)
	}
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := mutate(dbent.NewTxContext(ctx, tx)); err != nil {
		return err
	}
	return tx.Commit()
}
func (r *apiKeyRepository) updateWithGroups(ctx context.Context, key *service.APIKey, fields service.APIKeyUpdateFields) error {
	return r.withGroupTransaction(ctx, func(ctx context.Context) error {
		requested := key.GroupIDs
		if !fields.GroupIDs {
			requested = nil
			if key.GroupID != nil {
				requested = []int64{*key.GroupID}
			}
		}
		if err := r.lockBindingGroups(ctx, requested); err != nil {
			return err
		}
		current, err := r.lockAPIKeyGroups(ctx, key.ID)
		if err != nil {
			return err
		}
		if fields.GroupIDsNoExpansion {
			for _, id := range key.GroupIDs {
				if !slices.Contains(current.ConfiguredGroupIDs(), id) {
					return infraerrors.Conflict("API_KEY_GROUP_CHANGED", "API key groups changed; please retry")
				}
			}
		}
		if !fields.GroupIDs {
			key.GroupIDs = legacyAPIKeyGroupChange(current, key.GroupID)
		}
		if err := r.update(ctx, key, fields); err != nil {
			return err
		}
		if !fields.GroupIDs {
			client := clientFromContext(ctx, r.client)
			if key.GroupID == nil {
				_, err = client.ExecContext(ctx, "DELETE FROM api_key_groups WHERE api_key_id = $1", key.ID)
			} else {
				_, err = client.ExecContext(ctx, "DELETE FROM api_key_groups WHERE api_key_id = $1 AND group_id = $2", key.ID, *key.GroupID)
			}
			return err
		}
		return r.replaceExtraGroups(ctx, key)
	})
}
func (r *apiKeyRepository) lockBindingGroups(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	client := clientFromContext(ctx, r.client)
	if r.client.Driver().Dialect() == dialect.Postgres {
		return lockLiveGroups(ctx, client, ids)
	}
	for _, id := range ids {
		var liveID int64
		if err := scanSingleRow(ctx, client, "SELECT id FROM groups WHERE id = $1 AND deleted_at IS NULL", []any{id}, &liveID); err != nil {
			return err
		}
	}
	return nil
}
func (r *apiKeyRepository) lockAPIKeyGroups(ctx context.Context, id int64) (*service.APIKey, error) {
	query := "SELECT group_id FROM api_keys WHERE id = $1 AND deleted_at IS NULL"
	if r.client.Driver().Dialect() == dialect.Postgres {
		query += " FOR UPDATE"
	}
	client := clientFromContext(ctx, r.client)
	rows, err := client.QueryContext(ctx, query, id)
	if err != nil {
		return nil, err
	}
	var primary *int64
	if !rows.Next() {
		err := rows.Err()
		_ = rows.Close()
		if err != nil {
			return nil, err
		}
		return nil, service.ErrAPIKeyNotFound
	}
	err = rows.Scan(&primary)
	closeErr := rows.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	keys := []service.APIKey{{ID: id, GroupID: primary}}
	if err := r.attachGroupIDs(ctx, keys); err != nil {
		return nil, err
	}
	return &keys[0], nil
}
func legacyAPIKeyGroupChange(current *service.APIKey, primary *int64) []int64 {
	if primary == nil {
		return []int64{}
	}
	ids := []int64{*primary}
	for _, id := range current.GroupIDs {
		if id != *primary && (current.GroupID == nil || id != *current.GroupID) {
			ids = append(ids, id)
		}
	}
	return ids
}

func (r *apiKeyRepository) replaceExtraGroups(ctx context.Context, key *service.APIKey) error {
	client := clientFromContext(ctx, r.client)
	if _, err := client.ExecContext(ctx, `DELETE FROM api_key_groups WHERE api_key_id = $1`, key.ID); err != nil {
		return err
	}
	if key.GroupID == nil {
		return nil
	}
	ids := slices.Clone(key.GroupIDs)
	slices.Sort(ids)
	for _, id := range ids {
		if id == *key.GroupID {
			continue
		}
		if _, err := client.ExecContext(ctx, `INSERT INTO api_key_groups (api_key_id, group_id) VALUES ($1, $2)`, key.ID, id); err != nil {
			return fmt.Errorf("save API key groups: %w", err)
		}
	}
	return nil
}

func (r *apiKeyRepository) boundAPIKeyIDsForUpdate(ctx context.Context, groupID int64, userID *int64) ([]int64, error) {
	args := []any{groupID}
	query := `SELECT k.id FROM api_keys k WHERE k.deleted_at IS NULL AND
		(k.group_id = $1 OR EXISTS (SELECT 1 FROM api_key_groups b WHERE b.api_key_id = k.id AND b.group_id = $1))`
	if userID != nil {
		query += " AND k.user_id = $2"
		args = append(args, *userID)
	}
	query += " ORDER BY k.id"
	if r.client.Driver().Dialect() == dialect.Postgres {
		query += " FOR UPDATE"
	}
	rows, err := clientFromContext(ctx, r.client).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// 主组删除清空整个绑定，不将附加组自动提升为新主组。
func (r *apiKeyRepository) clearGroupBindings(ctx context.Context, groupID int64) (int64, error) {
	ids, err := r.boundAPIKeyIDsForUpdate(ctx, groupID, nil)
	if err != nil {
		return 0, err
	}
	var affected int64
	client := clientFromContext(ctx, r.client)
	for _, id := range ids {
		key, err := r.lockAPIKeyGroups(ctx, id)
		if err != nil {
			return 0, err
		}
		primary := key.GroupID != nil && *key.GroupID == groupID
		if primary {
			key.GroupID, key.GroupIDs = nil, []int64{}
			affected++
			if err := r.update(ctx, key, service.APIKeyUpdateFields{GroupID: true}); err != nil {
				return 0, err
			}
			if _, err := client.ExecContext(ctx, "DELETE FROM api_key_groups WHERE api_key_id = $1", id); err != nil {
				return 0, err
			}
			continue
		}
		// 不重建其它附加组，避免和另一个组删除形成组锁/Key锁反向等待。
		if _, err := client.ExecContext(ctx, "DELETE FROM api_key_groups WHERE api_key_id = $1 AND group_id = $2", id, groupID); err != nil {
			return 0, err
		}
		if _, err := client.APIKey.Update().Where(apikey.IDEQ(id), apikey.DeletedAtIsNil()).SetUpdatedAt(time.Now()).Save(ctx); err != nil {
			return 0, err
		}
	}
	return affected, nil
}

func (r *apiKeyRepository) replaceGroupBindings(ctx context.Context, userID, oldGroupID, newGroupID int64) (int64, error) {
	ids, err := r.boundAPIKeyIDsForUpdate(ctx, oldGroupID, &userID)
	if err != nil {
		return 0, err
	}
	client := clientFromContext(ctx, r.client)
	for _, id := range ids {
		key, err := r.lockAPIKeyGroups(ctx, id)
		if err != nil {
			return 0, err
		}
		if key.GroupID != nil && *key.GroupID == oldGroupID {
			key.GroupID = &newGroupID
			if err := r.update(ctx, key, service.APIKeyUpdateFields{GroupID: true}); err != nil {
				return 0, err
			}
			if _, err := client.ExecContext(ctx, "DELETE FROM api_key_groups WHERE api_key_id = $1 AND group_id IN ($2, $3)", id, oldGroupID, newGroupID); err != nil {
				return 0, err
			}
			continue
		}
		if _, err := client.ExecContext(ctx, "DELETE FROM api_key_groups WHERE api_key_id = $1 AND group_id = $2", id, oldGroupID); err != nil {
			return 0, err
		}
		if key.GroupID != nil && *key.GroupID != newGroupID {
			if _, err := client.ExecContext(ctx, "INSERT INTO api_key_groups(api_key_id, group_id) VALUES ($1, $2) ON CONFLICT DO NOTHING", id, newGroupID); err != nil {
				return 0, err
			}
		}
		if _, err := client.APIKey.Update().Where(apikey.IDEQ(id), apikey.DeletedAtIsNil()).SetUpdatedAt(time.Now()).Save(ctx); err != nil {
			return 0, err
		}
	}
	return int64(len(ids)), nil
}
