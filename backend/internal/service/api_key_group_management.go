package service

import (
	"context"
	"fmt"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const maxAPIKeyGroups = 20

// 请求选组会修改 GroupID；已保存的完整集合必须保留原主组顺序。
func (k *APIKey) ConfiguredGroupIDs() []int64 {
	if k == nil {
		return nil
	}
	if len(k.GroupIDs) > 0 {
		return append([]int64(nil), k.GroupIDs...)
	}
	if k.GroupID != nil {
		return []int64{*k.GroupID}
	}
	return []int64{}
}

func normalizeAPIKeyGroupIDs(primary *int64, ids []int64) ([]int64, error) {
	if ids == nil && primary != nil {
		ids = []int64{*primary}
	}
	if len(ids) > maxAPIKeyGroups {
		return nil, infraerrors.BadRequest("INVALID_API_KEY_GROUPS", "At most 20 groups may be selected")
	}
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return nil, infraerrors.BadRequest("INVALID_API_KEY_GROUPS", "Group IDs must be positive and unique")
		}
		seen[id] = true
	}
	if primary != nil && (len(ids) == 0 || ids[0] != *primary) {
		return nil, infraerrors.BadRequest("INVALID_API_KEY_GROUPS", "group_id must match the first group_ids entry")
	}
	return append([]int64{}, ids...), nil
}

func apiKeyPrimaryGroupID(ids []int64) *int64 {
	if len(ids) == 0 {
		return nil
	}
	id := ids[0]
	return &id
}

func cloneAPIKeyGroupID(id *int64) *int64 {
	if id == nil {
		return nil
	}
	copyID := *id
	return &copyID
}

func (s *APIKeyService) validateAPIKeyGroups(ctx context.Context, user *User, ids []int64) error {
	for _, id := range ids {
		group, err := s.groupRepo.GetByID(ctx, id)
		if err != nil {
			return fmt.Errorf("get group: %w", err)
		}
		if group == nil || len(ids) > 1 && !group.IsActive() || !s.canUserBindGroup(ctx, user, group) {
			return ErrGroupNotAllowed
		}
	}
	return nil
}

func (s *APIKeyService) allowAPIKeyAdditionalGroups(ctx context.Context, ids, saved []int64) (bool, error) {
	if len(ids) < 2 {
		return false, nil
	}
	previous := make(map[int64]bool, len(saved))
	for _, id := range saved {
		previous[id] = true
	}
	expands := false
	for _, id := range ids {
		expands = expands || !previous[id]
	}
	enabled, err := s.multiGroupEnabled(ctx)
	if expands && err != nil {
		return false, err
	}
	if expands && !enabled {
		return false, ErrAPIKeyMultiGroupDisabled
	}
	// 关闭或无法读取开关时，只允许锁内确认的现有集合删减，防旧快照复活已撤销绑定。
	return !enabled || err != nil, nil
}

func (s *APIKeyService) prepareAPIKeyCreateGroups(ctx context.Context, user *User, primary *int64, requested []int64) ([]int64, error) {
	ids, err := normalizeAPIKeyGroupIDs(primary, requested)
	if err != nil {
		return nil, err
	}
	if _, err := s.allowAPIKeyAdditionalGroups(ctx, ids, nil); err != nil {
		return nil, err
	}
	if err := s.validateAPIKeyGroups(ctx, user, ids); err != nil {
		return nil, err
	}
	return ids, nil
}

func (s *APIKeyService) prepareAPIKeyUpdateGroups(ctx context.Context, key *APIKey, req UpdateAPIKeyRequest, fields *APIKeyUpdateFields) error {
	if req.GroupID == nil && req.GroupIDs == nil {
		return nil
	}
	user, err := s.userRepo.GetByID(ctx, key.UserID)
	if err != nil {
		return fmt.Errorf("get user: %w", err)
	}
	var requested []int64
	if req.GroupIDs != nil {
		requested = append([]int64{}, (*req.GroupIDs)...)
	}
	ids, err := normalizeAPIKeyGroupIDs(req.GroupID, requested)
	if err != nil {
		return err
	}
	if req.GroupIDs != nil {
		noExpansion, err := s.allowAPIKeyAdditionalGroups(ctx, ids, key.ConfiguredGroupIDs())
		if err != nil {
			return err
		}
		fields.GroupIDsNoExpansion = noExpansion
	}
	if err := s.validateAPIKeyGroups(ctx, user, ids); err != nil {
		return err
	}
	if req.GroupIDs == nil && key.GroupID != nil && *key.GroupID == *req.GroupID {
		return nil
	}
	if req.GroupIDs == nil {
		for _, saved := range key.ConfiguredGroupIDs() {
			if (key.GroupID == nil || saved != *key.GroupID) && saved != ids[0] {
				ids = append(ids, saved)
			}
		}
	}
	key.GroupID, key.GroupIDs, key.Group = apiKeyPrimaryGroupID(ids), ids, nil
	fields.GroupID, fields.GroupIDs = true, req.GroupIDs != nil
	return nil
}
