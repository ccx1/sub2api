package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/lib/pq"
)

// 继续使用本地 canonical usage 的账号成本口径；只限制资源，不引入上游财务表。
func (r *usageLogRepository) GetAccountListStatsBatch(ctx context.Context, ids []int64, from, until time.Time) (map[int64]*usagestats.AccountStats, error) {
	result := make(map[int64]*usagestats.AccountStats, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	if r.db == nil {
		return nil, fmt.Errorf("account statistics database unavailable")
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `SET LOCAL statement_timeout='4000ms'`); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `SET LOCAL work_mem='8MB'`); err != nil {
		return nil, err
	}
	query := `SELECT account_id, COUNT(*) AS requests,
		COALESCE(SUM(input_tokens + output_tokens + cache_creation_tokens + cache_read_tokens), 0) AS tokens,
		COALESCE(SUM(COALESCE(account_stats_cost, total_cost) * COALESCE(account_rate_multiplier, 1)), 0) AS cost,
		COALESCE(SUM(total_cost), 0) AS standard_cost,
		COALESCE(SUM(actual_cost), 0) AS user_cost
		FROM usage_logs WHERE account_id = ANY($1) AND created_at >= $2 AND created_at < $3
		GROUP BY account_id`
	rows, err := tx.QueryContext(ctx, query, pq.Array(ids), from, until)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		stats := &usagestats.AccountStats{}
		if err := rows.Scan(&id, &stats.Requests, &stats.Tokens, &stats.Cost, &stats.StandardCost, &stats.UserCost); err != nil {
			_ = rows.Close()
			return nil, err
		}
		result[id] = stats
	}
	err, closeErr := rows.Err(), rows.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	// 只有完整查询并成功结束事务后，未命中账号才是已确认的零。
	for _, id := range ids {
		if result[id] == nil {
			result[id] = &usagestats.AccountStats{}
		}
	}
	return result, nil
}
