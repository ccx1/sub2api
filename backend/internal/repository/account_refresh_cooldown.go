package repository

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 只清除刷新开始时观察到的冷却，并与调度事件在同一语句中持久化。
func (r *accountRepository) ClearTempUnschedulableIfMatch(ctx context.Context, id int64, until time.Time, reason string) (bool, error) {
	if scoped := r.accountTransactionScope(ctx); scoped != r {
		return scoped.ClearTempUnschedulableIfMatch(ctx, id, until, reason)
	}
	result, err := r.sql.ExecContext(ctx, `WITH cleared AS (
 UPDATE accounts SET temp_unschedulable_until=NULL,temp_unschedulable_reason=NULL,updated_at=NOW()
 WHERE id=$1 AND deleted_at IS NULL AND temp_unschedulable_until=$2 AND COALESCE(temp_unschedulable_reason,'')=$3
 RETURNING id
) INSERT INTO scheduler_outbox(event_type,account_id,group_id,payload)
 SELECT $4,id,NULL,NULL FROM cleared`, id, until, reason, service.SchedulerOutboxEventAccountChanged)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil || affected == 0 {
		return false, err
	}
	r.syncSchedulerAccountSnapshot(ctx, id)
	return true, nil
}
