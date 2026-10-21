package service

import (
	"context"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	ErrVM2APIConnectionNotFound = infraerrors.NotFound("VM2API_CONNECTION_NOT_FOUND", "VM 连接不存在")
	ErrVM2APIConnectionInUse    = infraerrors.Conflict("VM2API_CONNECTION_IN_USE", "VM 连接仍被账号、托管历史或导入默认设置引用，不能删除")
)

func (s *VM2APIService) DeleteConnection(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return infraerrors.BadRequest("INVALID_VM2API_CONNECTION", "VM 连接 ID 不能为空")
	}
	if s == nil || s.repo == nil {
		return infraerrors.ServiceUnavailable("VM2API_UNAVAILABLE", "VM 托管服务不可用")
	}
	repo, ok := s.repo.(VM2APIConnectionDeleteRepository)
	if !ok {
		return infraerrors.ServiceUnavailable("VM2API_DELETE_UNAVAILABLE", "VM 连接删除服务不可用")
	}
	return repo.DeleteConnection(ctx, id)
}
