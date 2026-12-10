package service

import (
	"context"
	"math"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const groupUsagePolicySettingPrefix = "group_usage_policy:"

var ErrGroupUsageInactive = infraerrors.Forbidden("GROUP_USAGE_INACTIVE", "该分组因考核未达标或长期没有有效用量已隐藏，请联系管理员恢复")

type GroupUsagePolicyConfig struct {
	Enabled        bool       `json:"enabled"`
	WindowDays     int        `json:"window_days"`
	ThresholdM     float64    `json:"threshold_m"`
	QualifiedRate  float64    `json:"qualified_rate"`
	IdleDays       int        `json:"idle_days"`
	AssessmentDays int        `json:"assessment_days"`
	EnabledAt      *time.Time `json:"enabled_at,omitempty"`
}

func DefaultGroupUsagePolicyConfig() GroupUsagePolicyConfig {
	return GroupUsagePolicyConfig{WindowDays: 30, ThresholdM: 100, QualifiedRate: 0.5, IdleDays: 30, AssessmentDays: 30}
}

type GroupUsagePolicyUsage struct {
	Tokens           int64
	LastUsedAt       *time.Time
	RestoredAt       *time.Time
	UserCreatedAt    time.Time
	AssessmentDays   *int
	AssessedDeadline *time.Time
	AssessmentPassed *bool
}

type GroupUsagePolicyRepository interface {
	Usage(ctx context.Context, userID, groupID int64, since time.Time) (GroupUsagePolicyUsage, error)
	Restore(ctx context.Context, userID, groupID int64, at time.Time) error
	Backfill(ctx context.Context, groupID int64, since time.Time) error
	WindowTokens(ctx context.Context, userID, groupID int64, from, to time.Time) (int64, error)
	SaveAssessment(ctx context.Context, userID, groupID int64, deadline time.Time, passed bool) error
	SetAssessmentDays(ctx context.Context, userID, groupID int64, days *int) error
}

type GroupUsagePolicyConfigWriter interface {
	SaveConfig(ctx context.Context, groupID int64, cfg GroupUsagePolicyConfig) (GroupUsagePolicyConfig, error)
}

type GroupUsagePolicyState struct {
	Tokens                 int64      `json:"tokens"`
	Qualified              bool       `json:"qualified"`
	Hidden                 bool       `json:"hidden"`
	LastUsedAt             *time.Time `json:"last_used_at"`
	RestoredAt             *time.Time `json:"restored_at"`
	GraceStartedAt         time.Time  `json:"grace_started_at"`
	RateMultiplier         float64    `json:"rate_multiplier"`
	AssessmentDays         int        `json:"assessment_days"`
	AssessmentOverrideDays *int       `json:"assessment_override_days"`
	AssessmentDeadline     *time.Time `json:"assessment_deadline"`
	AssessmentPassed       *bool      `json:"assessment_passed"`
	InAssessment           bool       `json:"in_assessment"`
	HiddenReason           string     `json:"hidden_reason"`
	qualifiedRate          *float64
}

func validateGroupUsagePolicy(cfg GroupUsagePolicyConfig, baseRate float64) error {
	valid := cfg.WindowDays >= 1 && cfg.WindowDays <= 365 && cfg.IdleDays >= 0 && cfg.IdleDays <= 3650
	valid = valid && cfg.AssessmentDays >= 0 && cfg.AssessmentDays <= 3650
	valid = valid && cfg.ThresholdM > 0 && cfg.ThresholdM <= 1e6 && !math.IsNaN(cfg.ThresholdM)
	valid = valid && cfg.QualifiedRate >= 0 && !math.IsNaN(cfg.QualifiedRate) && !math.IsInf(cfg.QualifiedRate, 0)
	if !valid || (cfg.Enabled && cfg.QualifiedRate > baseRate) {
		return infraerrors.BadRequest("INVALID_GROUP_USAGE_POLICY", "请检查统计天数（1–365）、门槛 M（大于 0）、达标倍率（不高于原倍率）、考核及闲置天数（0–3650）")
	}
	return nil
}

func evaluateGroupUsagePolicy(cfg GroupUsagePolicyConfig, usage GroupUsagePolicyUsage, baseRate float64, now time.Time) GroupUsagePolicyState {
	state := GroupUsagePolicyState{Tokens: usage.Tokens, LastUsedAt: usage.LastUsedAt,
		RestoredAt: usage.RestoredAt, GraceStartedAt: usage.UserCreatedAt, RateMultiplier: baseRate}
	for _, at := range []*time.Time{cfg.EnabledAt, usage.RestoredAt} {
		if at != nil && at.After(state.GraceStartedAt) {
			state.GraceStartedAt = *at
		}
	}
	if !cfg.Enabled {
		return state
	}
	state.AssessmentDays = cfg.AssessmentDays
	state.AssessmentOverrideDays = usage.AssessmentDays
	if usage.AssessmentDays != nil {
		state.AssessmentDays = *usage.AssessmentDays
	}
	if state.AssessmentDays > 0 {
		deadline := state.GraceStartedAt.Add(time.Duration(state.AssessmentDays) * 24 * time.Hour)
		state.AssessmentDeadline = &deadline
		state.InAssessment = now.Before(deadline)
		if usage.AssessedDeadline != nil && usage.AssessedDeadline.Equal(deadline) {
			state.AssessmentPassed = usage.AssessmentPassed
		}
	}
	state.Qualified = usage.Tokens >= int64(math.Ceil(cfg.ThresholdM*1e6))
	if state.Qualified {
		state.RateMultiplier = math.Min(baseRate, cfg.QualifiedRate)
		rate := cfg.QualifiedRate
		state.qualifiedRate = &rate
	}
	anchor := state.GraceStartedAt
	if usage.LastUsedAt != nil && usage.LastUsedAt.After(anchor) {
		anchor = *usage.LastUsedAt
	}
	state.Hidden = !state.InAssessment && cfg.IdleDays > 0 && !now.Before(anchor.Add(time.Duration(cfg.IdleDays)*24*time.Hour))
	if state.Hidden {
		state.HiddenReason = "inactive"
	}
	if !state.InAssessment && state.AssessmentPassed != nil && !*state.AssessmentPassed {
		state.Hidden, state.HiddenReason = true, "assessment_failed"
	}
	return state
}
