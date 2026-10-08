package repository

import (
	"context"
	"slices"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	dbgroup "github.com/Wei-Shaw/sub2api/ent/group"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

func sameGroupIDSet(a, b []int64) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(slices.Compact(a), slices.Compact(b))
}

func rejectPrivateGroupBinding(ctx context.Context, client *dbent.Client, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	exists, err := client.Group.Query().Where(dbgroup.IDIn(ids...), dbgroup.ExclusiveOwnerUserIDNotNil()).Exist(ctx)
	if err != nil {
		return err
	}
	if exists {
		return infraerrors.BadRequest("EXCLUSIVE_GROUP_PROTECTED", "私有分组仅通过独享激活绑定账号")
	}
	return nil
}

func protectPrivateUserGroups(ctx context.Context, client *dbent.Client, userID int64, ids []int64) ([]int64, error) {
	groups, err := client.Group.Query().Where(dbgroup.ExclusiveOwnerUserIDNotNil(),
		dbgroup.Or(dbgroup.IDIn(ids...), dbgroup.ExclusiveOwnerUserIDEQ(userID))).All(ctx)
	if err != nil {
		return nil, err
	}
	result := slices.Clone(ids)
	for _, group := range groups {
		if *group.ExclusiveOwnerUserID != userID {
			return nil, infraerrors.BadRequest("EXCLUSIVE_GROUP_OWNER", "不能将其他用户的私有组授权给该用户")
		}
		if !slices.Contains(result, group.ID) {
			result = append(result, group.ID)
		}
	}
	return result, nil
}
