package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

const groupUsagePolicyConfigSQL = `
INSERT INTO settings (key, value, updated_at) VALUES ($1, $2, statement_timestamp())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at`

const groupUsagePolicyConfigLockSQL = `SELECT pg_advisory_xact_lock(hashtextextended('group_usage_policy:' || $1::text, 0))`
const groupUsagePolicyConfigGroupSQL = `SELECT rate_multiplier FROM groups WHERE id = $1 AND deleted_at IS NULL FOR NO KEY UPDATE`
const groupUsagePolicyPreviousConfigSQL = `SELECT value FROM settings WHERE key = $1 FOR UPDATE`

// SaveConfig 在同一分组锁内推导考核起点、发布规则并补齐历史用量。
func (r *groupUsagePolicyRepository) SaveConfig(ctx context.Context, groupID int64, cfg service.GroupUsagePolicyConfig) (service.GroupUsagePolicyConfig, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return cfg, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SET LOCAL lock_timeout = '5s'`); err != nil {
		return cfg, err
	}
	if _, err := tx.ExecContext(ctx, groupUsagePolicyConfigLockSQL, groupID); err != nil {
		return cfg, err
	}
	cfg, err = prepareLockedGroupUsagePolicyConfig(ctx, tx, groupID, cfg)
	if err != nil {
		return cfg, err
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return cfg, err
	}
	key := "group_usage_policy:" + strconv.FormatInt(groupID, 10)
	if _, err := tx.ExecContext(ctx, groupUsagePolicyConfigSQL, key, string(raw)); err != nil {
		return cfg, err
	}
	if cfg.Enabled {
		if _, err := tx.ExecContext(ctx, groupUsagePolicyBackfillSQL, groupID, time.Now().UTC().Add(-365*24*time.Hour)); err != nil {
			return cfg, err
		}
	}
	return cfg, tx.Commit()
}

func prepareLockedGroupUsagePolicyConfig(ctx context.Context, tx *sql.Tx, groupID int64, cfg service.GroupUsagePolicyConfig) (service.GroupUsagePolicyConfig, error) {
	var baseRate float64
	err := tx.QueryRowContext(ctx, groupUsagePolicyConfigGroupSQL, groupID).Scan(&baseRate)
	if errors.Is(err, sql.ErrNoRows) {
		return cfg, service.ErrGroupNotFound
	}
	if err != nil {
		return cfg, err
	}
	if cfg.Enabled && cfg.QualifiedRate > baseRate {
		return cfg, infraerrors.BadRequest("INVALID_GROUP_USAGE_POLICY", "达标倍率不能高于当前分组原倍率")
	}
	previous := service.DefaultGroupUsagePolicyConfig()
	var raw string
	err = tx.QueryRowContext(ctx, groupUsagePolicyPreviousConfigSQL, "group_usage_policy:"+strconv.FormatInt(groupID, 10)).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return cfg, err
	}
	if err == nil {
		if err := json.Unmarshal([]byte(raw), &previous); err != nil {
			return cfg, err
		}
	}
	cfg.EnabledAt = previous.EnabledAt
	changed := cfg.WindowDays != previous.WindowDays || cfg.ThresholdM != previous.ThresholdM || cfg.AssessmentDays != previous.AssessmentDays
	if cfg.Enabled && (!previous.Enabled || previous.EnabledAt == nil || changed) {
		at := time.Now().UTC().Truncate(time.Microsecond)
		cfg.EnabledAt = &at
	}
	return cfg, nil
}
