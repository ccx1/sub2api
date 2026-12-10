package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type groupUsagePolicyRepository struct{ db *sql.DB }

func NewGroupUsagePolicyRepository(db *sql.DB) service.GroupUsagePolicyRepository {
	return &groupUsagePolicyRepository{db: db}
}

const groupUsagePolicyUsageSQL = `
SELECT COALESCE((
	SELECT SUM(e.tokens) FROM group_usage_policy_events e
	WHERE e.user_id = u.id AND e.group_id = $2
		AND e.created_at >= $3 AND e.created_at <= CURRENT_TIMESTAMP
), 0), a.last_used_at, a.restored_at, u.created_at,
	a.assessment_days, a.assessed_deadline, a.assessment_passed
FROM users u
LEFT JOIN group_usage_policy_activity a ON a.user_id = u.id AND a.group_id = $2
WHERE u.id = $1 AND u.deleted_at IS NULL`

func (r *groupUsagePolicyRepository) Usage(ctx context.Context, userID, groupID int64, since time.Time) (service.GroupUsagePolicyUsage, error) {
	var result service.GroupUsagePolicyUsage
	var lastUsed, restored, assessedDeadline sql.NullTime
	var assessmentDays sql.NullInt64
	var assessmentPassed sql.NullBool
	err := r.db.QueryRowContext(ctx, groupUsagePolicyUsageSQL, userID, groupID, since).
		Scan(&result.Tokens, &lastUsed, &restored, &result.UserCreatedAt, &assessmentDays, &assessedDeadline, &assessmentPassed)
	if errors.Is(err, sql.ErrNoRows) {
		return result, service.ErrUserNotFound
	}
	if err != nil {
		return result, err
	}
	if lastUsed.Valid {
		result.LastUsedAt = &lastUsed.Time
	}
	if restored.Valid {
		result.RestoredAt = &restored.Time
	}
	if assessmentDays.Valid {
		days := int(assessmentDays.Int64)
		result.AssessmentDays = &days
	}
	if assessedDeadline.Valid {
		result.AssessedDeadline = &assessedDeadline.Time
	}
	if assessmentPassed.Valid {
		result.AssessmentPassed = &assessmentPassed.Bool
	}
	return result, nil
}

const groupUsagePolicyRestoreSQL = `
WITH live_user AS (
	SELECT id FROM users WHERE id = $1 AND deleted_at IS NULL
), live_group AS (
	SELECT id FROM groups WHERE id = $2 AND deleted_at IS NULL
), restored AS (
	INSERT INTO group_usage_policy_activity (user_id, group_id, restored_at)
	SELECT u.id, g.id, $3 FROM live_user u CROSS JOIN live_group g WHERE TRUE
	ON CONFLICT (user_id, group_id) DO UPDATE
	SET restored_at = GREATEST(group_usage_policy_activity.restored_at, EXCLUDED.restored_at),
		assessed_deadline = NULL, assessment_passed = NULL
	RETURNING user_id
)
SELECT EXISTS(SELECT 1 FROM live_user), EXISTS(SELECT 1 FROM live_group)`

func (r *groupUsagePolicyRepository) Restore(ctx context.Context, userID, groupID int64, at time.Time) error {
	var userExists, groupExists bool
	if err := r.db.QueryRowContext(ctx, groupUsagePolicyRestoreSQL, userID, groupID, at).
		Scan(&userExists, &groupExists); err != nil {
		return err
	}
	if !userExists {
		return service.ErrUserNotFound
	}
	if !groupExists {
		return service.ErrGroupNotFound
	}
	return nil
}

const groupUsagePolicyBackfillSQL = `
WITH source AS (
	SELECT ul.id AS usage_id, ul.user_id, ul.group_id, ul.created_at,
		ul.input_tokens::bigint + ul.output_tokens::bigint +
		ul.cache_creation_tokens::bigint + ul.cache_read_tokens::bigint AS tokens
	FROM usage_logs ul
	JOIN users u ON u.id = ul.user_id AND u.deleted_at IS NULL
	JOIN groups g ON g.id = ul.group_id AND g.deleted_at IS NULL
	WHERE ul.group_id = $1 AND ul.created_at >= GREATEST($2, statement_timestamp() - INTERVAL '365 days')
		AND ul.created_at <= statement_timestamp()
), inserted AS (
	INSERT INTO group_usage_policy_events (usage_id, user_id, group_id, created_at, tokens)
	SELECT usage_id, user_id, group_id, created_at, tokens FROM source WHERE tokens > 0
	ON CONFLICT (usage_id) DO NOTHING
	RETURNING usage_id
)
INSERT INTO group_usage_policy_activity (user_id, group_id, last_used_at)
SELECT user_id, group_id, MAX(created_at) FROM source WHERE tokens > 0 GROUP BY user_id, group_id
ON CONFLICT (user_id, group_id) DO UPDATE
SET last_used_at = GREATEST(group_usage_policy_activity.last_used_at, EXCLUDED.last_used_at)`

func (r *groupUsagePolicyRepository) Backfill(ctx context.Context, groupID int64, since time.Time) error {
	_, err := r.db.ExecContext(ctx, groupUsagePolicyBackfillSQL, groupID, since)
	return err
}
