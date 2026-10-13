package repository

import (
	"context"
	"errors"
)

func (r *accountRepository) VM2APIExecutionBlocked(ctx context.Context, id int64) (bool, error) {
	var blocked bool
	if r.sql == nil {
		return true, errors.New("账号执行状态查询不可用")
	}
	rows, err := r.sql.QueryContext(ctx, `SELECT COALESCE(extra->>'execution_mode','local')='vm2api' FROM accounts WHERE id=$1 AND deleted_at IS NULL`, id)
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
