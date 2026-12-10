package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

type lockedGroupUsagePolicy struct {
	config           service.GroupUsagePolicyConfig
	userCreatedAt    time.Time
	restoredAt       *time.Time
	prunedAt         *time.Time
	assessmentDays   *int
	assessedDeadline *time.Time
	assessmentPassed *bool
}

func (r *groupUsagePolicyRepository) beginGroupUsagePolicyActivity(ctx context.Context, groupID int64) (*sql.Tx, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, groupUsagePolicyAssessmentLockSQL, groupID); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return tx, nil
}

const groupUsagePolicyEnsureActivitySQL = `
WITH live_user AS (SELECT id FROM users WHERE id=$1 AND deleted_at IS NULL),
live_group AS (SELECT id FROM groups WHERE id=$2 AND deleted_at IS NULL),
added AS (
	INSERT INTO group_usage_policy_activity(user_id,group_id)
	SELECT u.id,g.id FROM live_user u CROSS JOIN live_group g WHERE TRUE
	ON CONFLICT(user_id,group_id) DO NOTHING RETURNING user_id
)
SELECT EXISTS(SELECT 1 FROM live_user),EXISTS(SELECT 1 FROM live_group)`

const groupUsagePolicyLockedActivitySQL = `
SELECT a.assessment_days,a.assessed_deadline,a.assessment_passed,a.restored_at,a.pruned_at,u.created_at,s.value
FROM group_usage_policy_activity a
JOIN users u ON u.id=a.user_id AND u.deleted_at IS NULL
JOIN groups g ON g.id=a.group_id AND g.deleted_at IS NULL
LEFT JOIN settings s ON s.key='group_usage_policy:' || a.group_id::text
WHERE a.user_id=$1 AND a.group_id=$2 FOR UPDATE OF a`

func lockGroupUsagePolicyActivity(ctx context.Context, tx *sql.Tx, userID, groupID int64) (lockedGroupUsagePolicy, error) {
	var result lockedGroupUsagePolicy
	var userExists, groupExists bool
	if err := tx.QueryRowContext(ctx, groupUsagePolicyEnsureActivitySQL, userID, groupID).Scan(&userExists, &groupExists); err != nil {
		return result, err
	}
	if !userExists {
		return result, service.ErrUserNotFound
	}
	if !groupExists {
		return result, service.ErrGroupNotFound
	}
	var days sql.NullInt64
	var deadline, restored, pruned sql.NullTime
	var passed sql.NullBool
	var raw sql.NullString
	if err := tx.QueryRowContext(ctx, groupUsagePolicyLockedActivitySQL, userID, groupID).
		Scan(&days, &deadline, &passed, &restored, &pruned, &result.userCreatedAt, &raw); err != nil {
		return result, err
	}
	result.config = service.DefaultGroupUsagePolicyConfig()
	if raw.Valid {
		if err := json.Unmarshal([]byte(raw.String), &result.config); err != nil {
			return result, err
		}
	}
	result.restoredAt, result.prunedAt, result.assessedDeadline = groupUsagePolicyTime(restored), groupUsagePolicyTime(pruned), groupUsagePolicyTime(deadline)
	if days.Valid {
		value := int(days.Int64)
		result.assessmentDays = &value
	}
	if passed.Valid {
		result.assessmentPassed = &passed.Bool
	}
	return result, nil
}

func groupUsagePolicyTime(at sql.NullTime) *time.Time {
	if !at.Valid {
		return nil
	}
	return &at.Time
}

func (p lockedGroupUsagePolicy) effectiveDays(override *int) int {
	if override != nil {
		return *override
	}
	return p.config.AssessmentDays
}

func (p lockedGroupUsagePolicy) deadline(override *int) time.Time {
	anchor := p.userCreatedAt
	for _, at := range []*time.Time{p.config.EnabledAt, p.restoredAt} {
		if at != nil && at.After(anchor) {
			anchor = *at
		}
	}
	return anchor.Add(time.Duration(p.effectiveDays(override)) * 24 * time.Hour).Truncate(time.Microsecond)
}

func groupUsageHistoryUnavailable() error {
	return infraerrors.Conflict("GROUP_USAGE_HISTORY_UNAVAILABLE", "历史考核用量已超出保留范围，请联系管理员恢复考核后再调整")
}

func groupUsagePolicyChanged() error {
	return infraerrors.Conflict("GROUP_USAGE_POLICY_CHANGED", "分组考核配置已变化，请刷新后重试")
}
