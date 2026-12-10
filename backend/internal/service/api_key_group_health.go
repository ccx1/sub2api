package service

import (
	"context"
	"errors"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// BillingGroups 只读取当前钥匙实际绑定且所属用户仍可使用的分组，不选择计费线路。
func (s *APIKeyService) BillingGroups(ctx context.Context, key *APIKey) ([]*APIKey, error) {
	if s == nil || s.groupRepo == nil || key == nil || key.User == nil {
		return nil, infraerrors.ServiceUnavailable("GROUP_HEALTH_UNAVAILABLE", "Group authorization unavailable")
	}
	if len(key.ConfiguredGroupIDs()) > 1 {
		return s.ModelListingGroups(ctx, key, nil)
	}
	if key.GroupID == nil {
		return nil, nil
	}
	group, err := s.groupRepo.GetByIDLite(ctx, *key.GroupID)
	if errors.Is(err, ErrGroupNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if group == nil || !group.IsActive() || !s.canUserBindGroup(ctx, key.User, group) {
		return nil, nil
	}
	bound := *key
	bound.Group = group
	return []*APIKey{&bound}, nil
}
