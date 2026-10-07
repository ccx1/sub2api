package repository

import (
	"context"
	"database/sql"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *qualityAdmissionRepository) Snapshot(ctx context.Context, page, size int) (*service.QualityAdmissionSnapshot, error) {
	return r.RuleSnapshot(ctx, 1, page, size)
}

func (r *qualityAdmissionRepository) RuleSnapshot(ctx context.Context, ruleID int64, page, size int) (*service.QualityAdmissionSnapshot, error) {
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	policy, err := readAdmissionRule(ctx, tx, ruleID)
	if err != nil {
		return nil, err
	}
	snapshot := &service.QualityAdmissionSnapshot{Policy: *policy, Page: page, PageSize: size, Items: []service.QualityAdmissionCandidate{}}
	summary := &snapshot.Summary
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*),COUNT(*) FILTER(WHERE status='admitted'),
		COUNT(*) FILTER(WHERE status='standby'),COUNT(*) FILTER(WHERE status IN ('pending','checking')),
		COUNT(*) FILTER(WHERE status IN ('failed','ineligible','conflict')) FROM quality_admission_candidates WHERE rule_id=$1`, ruleID).
		Scan(&snapshot.Total, &summary.ManagedMembers, &summary.Standby, &summary.Checking, &summary.Failed)
	if err != nil {
		return nil, err
	}
	if summary.Members, err = admissionMemberCount(ctx, tx, policy); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT c.account_id,c.rule_id,a.name,EXISTS(SELECT 1 FROM shared_pool_accounts s WHERE s.account_id=c.account_id),
			c.status,c.consecutive_passes,c.attempts,c.reason,c.last_checked_at,c.next_check_at,c.qualified_at,c.admitted_at,
			COALESCE((c.membership->>'continuous_checking')::boolean,false),
			COALESCE((c.membership->>'continuous_attempts')::integer,0),c.updated_at
		FROM quality_admission_candidates c JOIN accounts a ON a.id=c.account_id
		WHERE c.rule_id=$3 ORDER BY c.updated_at DESC,c.account_id DESC LIMIT $1 OFFSET $2`, size, int64(page-1)*int64(size), ruleID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var item service.QualityAdmissionCandidate
		var continuousChecking sql.NullBool
		if err = rows.Scan(&item.AccountID, &item.RuleID, &item.AccountName, &item.Shared, &item.Status, &item.ConsecutivePasses, &item.Attempts, &item.Reason,
			&item.LastCheckedAt, &item.NextCheckAt, &item.QualifiedAt, &item.AdmittedAt, &continuousChecking, &item.ContinuousAttempts, &item.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		item.ContinuousChecking = continuousChecking.Valid && continuousChecking.Bool
		snapshot.Items = append(snapshot.Items, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return snapshot, nil
}
