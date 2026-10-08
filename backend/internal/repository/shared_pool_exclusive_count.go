package repository

import "context"

// 权益统计不受质检、限流或管理员临时停用影响，只返回全站数量。
func (r *sharedPoolRepository) CountExclusiveAccounts(ctx context.Context) (int64, error) {
	var count int64
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM exclusive_account_grants g
		JOIN accounts a ON a.id=g.account_id JOIN shared_pool_accounts s ON s.account_id=a.id
		WHERE s.exclusive_mode AND a.deleted_at IS NULL AND g.revoked_at IS NULL
		AND g.expires_at>NOW() AND g.owner_user_id=s.owner_user_id`).Scan(&count)
	return count, err
}
