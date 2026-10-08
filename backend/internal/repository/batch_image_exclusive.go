package repository

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 回收权限固定在原任务和原激活事件，不使用账号当前的新权益授权旧任务。
func (r *accountRepository) BatchImageExclusiveRecoveryAllowed(ctx context.Context, job *service.BatchImageJob) (bool, error) {
	if job == nil || job.AccountID == nil {
		return false, nil
	}
	rows, err := r.sql.QueryContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM batch_image_jobs b
 JOIN exclusive_grant_events e ON e.id=b.exclusive_event_id
 JOIN groups g ON g.id=b.exclusive_group_id
 WHERE b.batch_id=$1 AND b.user_id=$2 AND b.account_id=$3
 AND b.billing_mode='exclusive' AND b.exclusive_event_id=$4
 AND b.exclusive_group_id=$5 AND b.exclusive_grant_version=$6
 AND b.exclusive_identity=$7 AND b.exclusive_with_proxy=$8
 AND b.provider_job_name IS NOT NULL AND b.provider_job_name<>''
 AND b.provider_job_name=$9 AND b.provider=$10
 AND e.account_id=b.account_id AND e.owner_user_id=b.user_id
 AND e.upstream_identity=b.exclusive_identity AND e.with_proxy=b.exclusive_with_proxy
 AND g.exclusive_owner_user_id=b.user_id
 AND e.activated_at<=b.created_at AND e.expires_at>b.created_at
 )`, job.BatchID, job.UserID, *job.AccountID, job.ExclusiveEventID, job.ExclusiveGroupID,
		job.ExclusiveGrantVersion, job.ExclusiveIdentity, job.ExclusiveWithProxy,
		job.ProviderJobName, job.Provider)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	var allowed bool
	if rows.Next() {
		err = rows.Scan(&allowed)
	}
	if err != nil {
		return false, err
	}
	return allowed, rows.Err()
}
