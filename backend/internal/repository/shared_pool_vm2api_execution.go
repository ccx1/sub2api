package repository

import (
	"context"
	"database/sql"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 本次目标模式优先，退出 VM 后恢复独享码原本的本地代理约束。
func sharedVM2APIUpdateExecution(ctx context.Context, tx *sql.Tx, id int64, patch map[string]any) (bool, error) {
	if mode, exists := patch[service.AccountExecutionModeExtraKey]; exists {
		return mode == service.AccountExecutionModeVM2API, nil
	}
	var vm bool
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(extra->>'execution_mode','local')='vm2api' FROM accounts WHERE id=$1`, id).Scan(&vm)
	return vm, err
}
