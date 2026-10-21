package repository

import (
	"context"
	"errors"
)

// VM2APIExecutionBlocked 在本地执行前回读主库：VM 模式账号禁止本地直连；
// 已切回本地、但残留 VM 尚未确认停止的账号也先挡住，避免同一个上游账号同时在 VM 出口和本地出口在线。
func (r *accountRepository) VM2APIExecutionBlocked(ctx context.Context, id int64) (bool, error) {
	var blocked bool
	if r.sql == nil {
		return true, errors.New("账号执行状态查询不可用")
	}
	rows, err := r.sql.QueryContext(ctx, `SELECT COALESCE(a.extra->>'execution_mode','local')='vm2api'
        OR COALESCE(b.observed_state NOT IN ('stopped','deleted'),FALSE)
        FROM accounts a LEFT JOIN vm2api_account_bindings b ON b.account_id=a.id
        WHERE a.id=$1 AND a.deleted_at IS NULL`, id)
	if err != nil {
		return true, err
	}
	defer rows.Close()
	if !rows.Next() {
		return true, rows.Err()
	}
	err = rows.Scan(&blocked)
	return blocked, err
}
