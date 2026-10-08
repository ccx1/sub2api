package repository

import (
	"context"
	"database/sql"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 缺规则不阻断激活；补齐规则后由质检循环发现，不让配置保存承担全站迁移。
func discoverExclusiveAdmission(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT e.account_id FROM exclusive_account_grants e
		JOIN accounts a ON a.id=e.account_id JOIN shared_pool_accounts s ON s.account_id=a.id
		JOIN users u ON u.id=s.owner_user_id JOIN exclusive_hosting_settings settings ON settings.id=1
		WHERE s.exclusive_mode AND NOT s.admin_disabled AND a.deleted_at IS NULL
		AND u.status='active' AND u.deleted_at IS NULL AND e.revoked_at IS NULL AND e.expires_at>NOW()
		AND a.extra->>'exclusive_quality_status'='unconfigured'
		AND settings.config->'quality_rule_ids' ? a.platform ORDER BY e.account_id`)
	if err != nil {
		return err
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range ids {
		a, err := lockAdmissionAccount(ctx, tx, id)
		if err != nil {
			return err
		}
		if !a.Authorized {
			continue
		}
		rule, err := exclusiveAdmissionRule(ctx, tx, a.Account)
		if err != nil {
			return err
		}
		if rule == nil {
			continue
		}
		groupID := service.QualityAdmissionPrivateGroupID(a.Account)
		if err = reconcileExclusiveQualityAdmission(ctx, tx, a.Account, groupID); err != nil {
			return err
		}
		if err = admissionGroupChanged(ctx, tx, id, a.GroupIDs); err != nil {
			return err
		}
	}
	return nil
}
