package repository

import (
	"context"
	"database/sql"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 必须在账号锁内读取权益；extra 仅作缓存镜像，不能为后台检测授予权限。
func authorizeExclusiveAdmission(ctx context.Context, tx *sql.Tx, a *admissionAccount, ownerID int64) (bool, error) {
	return readExclusiveAdmissionGrant(ctx, tx, a, ownerID, true)
}

func readExclusiveAdmissionGrant(ctx context.Context, tx *sql.Tx, a *admissionAccount, ownerID int64, lock bool) (bool, error) {
	if a.Extra["exclusive_mode"] != true {
		return false, nil
	}
	var groupID int64
	var expires time.Time
	var identity, identitySource string
	query := `SELECT e.group_id,e.expires_at,s.upstream_identity,COALESCE(s.upstream_identity_source,'') FROM exclusive_account_grants e
		JOIN groups g ON g.id=e.group_id JOIN shared_pool_accounts s ON s.account_id=e.account_id
		WHERE e.account_id=$1 AND e.owner_user_id=$2 AND s.owner_user_id=$2 AND s.exclusive_mode
		AND e.upstream_identity=s.upstream_identity AND NOT s.admin_disabled
		AND e.revoked_at IS NULL AND e.expires_at>NOW() AND e.finalized_at IS NULL
		AND g.exclusive_owner_user_id=$2 AND g.deleted_at IS NULL AND g.status='active'`
	if lock {
		query += ` FOR SHARE OF e,g`
	}
	err := tx.QueryRowContext(ctx, query, a.ID, ownerID).Scan(&groupID, &expires, &identity, &identitySource)
	if admissionNoRows(err) {
		a.Extra["exclusive_active"] = false
		return false, nil
	}
	if err != nil {
		return false, err
	}
	currentIdentity := service.ExclusiveUpstreamIdentity(a.Platform, a.Credentials, a.Type)
	if currentIdentity != identity && !(currentIdentity == "" && identitySource == "admin") {
		a.Extra[service.ExclusiveActiveKey] = false
		return false, nil
	}
	a.Extra["exclusive_active"], a.Extra["exclusive_group_id"] = true, groupID
	a.Extra["exclusive_expires_at"] = expires.UTC().Format(time.RFC3339Nano)
	return true, nil
}

func preserveAdmissionPrivate(a *admissionAccount, current, desired []admissionGroupBinding) []admissionGroupBinding {
	id := service.QualityAdmissionPrivateGroupID(a.Account)
	if id <= 0 {
		return desired
	}
	return mergeAdmissionBindings(admissionBindingsForIDs(current, []int64{id}, a.Priority, 0), desired)
}

func validateAdmissionPrivateBinding(ctx context.Context, tx *sql.Tx, a *admissionAccount, groupID int64) (bool, error) {
	if groupID != service.QualityAdmissionPrivateGroupID(a.Account) || groupID <= 0 {
		return false, nil
	}
	var valid bool
	err := tx.QueryRowContext(ctx, `SELECT exclusive_owner_user_id=$2 AND platform=$3
		AND deleted_at IS NULL FROM groups WHERE id=$1 FOR SHARE`, groupID,
		sharedPoolOwnerID(a.Extra[service.SharedPoolOwnerKey]), a.Platform).Scan(&valid)
	if admissionNoRows(err) || err == nil && !valid {
		return false, infraerrors.BadRequest("QUALITY_ADMISSION_PRIVATE_GROUP", "独享私有分组归属已变化")
	}
	return valid, err
}

func sharedPoolOwnerID(value any) int64 {
	return service.QualityAdmissionPrivateGroupID(&service.Account{Extra: map[string]any{"exclusive_mode": true, "exclusive_group_id": value}})
}
