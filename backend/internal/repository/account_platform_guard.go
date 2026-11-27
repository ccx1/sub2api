package repository

import (
	"context"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 调用方已持有账号行锁；只接受管理员开始编辑时的同一平台、凭据类型和版本。
func validateAccountPlatformVersion(ctx context.Context, client *dbent.Client, id int64, expected *service.AccountPlatformChangeVersion) error {
	rows, err := client.QueryContext(ctx, `SELECT platform,type,updated_at FROM accounts WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, id)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return service.ErrAccountNotFound
	}
	var platform, kind string
	var version time.Time
	if err := rows.Scan(&platform, &kind, &version); err != nil {
		return err
	}
	if platform != expected.Platform || kind != expected.Type || !version.Equal(expected.UpdatedAt) {
		return infraerrors.Conflict("ACCOUNT_PLATFORM_CHANGED", "Account changed while preparing platform transition; retry")
	}
	return rows.Err()
}

func validateAccountPlatformGroups(ctx context.Context, client *dbent.Client, account *service.Account) error {
	rows, err := client.QueryContext(ctx, `SELECT EXISTS(SELECT 1 FROM accounts WHERE parent_account_id=$1 AND deleted_at IS NULL),
 EXISTS(SELECT 1 FROM shared_pool_accounts WHERE account_id=$1)`, account.ID)
	if err != nil {
		return err
	}
	var shadows, shared bool
	if !rows.Next() {
		_ = rows.Close()
		return service.ErrAccountNotFound
	}
	err = rows.Scan(&shadows, &shared)
	_ = rows.Close()
	if err != nil {
		return err
	}
	if shadows || shared {
		return infraerrors.BadRequest("ACCOUNT_PLATFORM_BOUND", "managed or shared account cannot change platform")
	}
	for _, id := range account.GroupIDs {
		groupRows, err := client.QueryContext(ctx, `SELECT platform,status,require_oauth_only FROM groups WHERE id=$1 AND deleted_at IS NULL FOR SHARE`, id)
		if err != nil {
			return err
		}
		var platform, status string
		var oauth bool
		if !groupRows.Next() {
			_ = groupRows.Close()
			return service.ErrGroupNotFound
		}
		err = groupRows.Scan(&platform, &status, &oauth)
		_ = groupRows.Close()
		if err != nil {
			return err
		}
		if status != service.StatusActive || platform != account.Platform && platform != service.PlatformComposite || oauth && account.Type != service.AccountTypeOAuth {
			return infraerrors.BadRequest("ACCOUNT_PLATFORM_GROUP", "target group changed or is incompatible")
		}
	}
	return nil
}
