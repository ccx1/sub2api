package repository

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

const groupUsagePolicyWindowSQL = `
SELECT COALESCE((
	SELECT SUM(e.tokens) FROM group_usage_policy_events e
	WHERE e.user_id = u.id AND e.group_id = $2 AND e.created_at >= $3 AND e.created_at < $4
), 0), a.pruned_at IS NULL OR $3::timestamptz >= a.pruned_at - INTERVAL '365 days'
FROM users u LEFT JOIN group_usage_policy_activity a ON a.user_id=u.id AND a.group_id=$2
WHERE u.id = $1 AND u.deleted_at IS NULL`

func (r *groupUsagePolicyRepository) WindowTokens(ctx context.Context, userID, groupID int64, from, to time.Time) (int64, error) {
	return readGroupUsagePolicyWindow(ctx, r.db, userID, groupID, from, to)
}

func readGroupUsagePolicyWindow(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, userID, groupID int64, from, to time.Time) (int64, error) {
	var tokens int64
	var retained bool
	err := db.QueryRowContext(ctx, groupUsagePolicyWindowSQL, userID, groupID, from, to).Scan(&tokens, &retained)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, service.ErrUserNotFound
	}
	if err == nil && !retained {
		return 0, groupUsageHistoryUnavailable()
	}
	return tokens, err
}

const groupUsagePolicyAssessmentLockSQL = `SELECT pg_advisory_xact_lock_shared(hashtextextended('group_usage_policy:' || $1::text, 0))`
const groupUsagePolicyAssessmentSQL = `UPDATE group_usage_policy_activity SET assessed_deadline=$3,assessment_passed=$4 WHERE user_id=$1 AND group_id=$2`

// 由锁定后的最新账本决定结果；调用方的预读值可能早于延迟提交的用量。
func (r *groupUsagePolicyRepository) SaveAssessment(ctx context.Context, userID, groupID int64, deadline time.Time, _ bool) error {
	tx, err := r.beginGroupUsagePolicyActivity(ctx, groupID)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	p, err := lockGroupUsagePolicyActivity(ctx, tx, userID, groupID)
	if err != nil {
		return err
	}
	if !p.config.Enabled || p.effectiveDays(p.assessmentDays) <= 0 || !p.deadline(p.assessmentDays).Equal(deadline) || deadline.After(time.Now()) {
		return groupUsagePolicyChanged()
	}
	if p.assessedDeadline != nil && p.assessedDeadline.Equal(deadline) && p.assessmentPassed != nil && *p.assessmentPassed {
		return tx.Commit()
	}
	from := deadline.Add(-time.Duration(p.config.WindowDays) * 24 * time.Hour)
	tokens, err := readGroupUsagePolicyWindow(ctx, tx, userID, groupID, from, deadline)
	if err != nil {
		return err
	}
	passed := tokens >= int64(math.Ceil(p.config.ThresholdM*1e6))
	if _, err := tx.ExecContext(ctx, groupUsagePolicyAssessmentSQL, userID, groupID, deadline, passed); err != nil {
		return err
	}
	return tx.Commit()
}

const groupUsagePolicyAssessmentDaysSQL = `
UPDATE group_usage_policy_activity SET assessment_days=$3,
	assessed_deadline=CASE WHEN $4 THEN assessed_deadline ELSE NULL END,
	assessment_passed=CASE WHEN $4 THEN assessment_passed ELSE NULL END
WHERE user_id=$1 AND group_id=$2`

func (r *groupUsagePolicyRepository) SetAssessmentDays(ctx context.Context, userID, groupID int64, days *int) error {
	if days != nil && (*days < 0 || *days > 3650) {
		return infraerrors.BadRequest("INVALID_ASSESSMENT_DAYS", "考核天数必须为 0–3650，留空表示沿用分组配置")
	}
	tx, err := r.beginGroupUsagePolicyActivity(ctx, groupID)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	p, err := lockGroupUsagePolicyActivity(ctx, tx, userID, groupID)
	if err != nil {
		return err
	}
	unchanged := p.effectiveDays(days) == p.effectiveDays(p.assessmentDays)
	deadline := p.deadline(days)
	if !unchanged && p.config.Enabled && p.effectiveDays(days) > 0 && !deadline.After(time.Now()) && p.prunedAt != nil {
		from := deadline.Add(-time.Duration(p.config.WindowDays) * 24 * time.Hour)
		if from.Before(p.prunedAt.Add(-365 * 24 * time.Hour)) {
			return groupUsageHistoryUnavailable()
		}
	}
	if _, err := tx.ExecContext(ctx, groupUsagePolicyAssessmentDaysSQL, userID, groupID, days, unchanged); err != nil {
		return err
	}
	return tx.Commit()
}
