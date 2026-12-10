//go:build unit

package repository

import (
	"context"
	"testing"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGroupUsagePolicyPostgresHistoricalOverrideRejectsPrunedEvidence(t *testing.T) {
	db := newGroupUsagePolicyPG(t)
	repo := NewGroupUsagePolicyRepository(db)
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	anchor, passedDeadline := now.Add(-500*24*time.Hour), now.Add(-470*24*time.Hour)
	_, err := db.Exec(`UPDATE users SET created_at=$1 WHERE id=1`, anchor.Add(-time.Hour))
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE settings SET value=jsonb_build_object('enabled',true,'assessment_days',30,'threshold_m',0.0001,'enabled_at',$1::timestamptz)::text WHERE key='group_usage_policy:1'`, anchor)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO group_usage_policy_activity(user_id,group_id,pruned_at,assessed_deadline,assessment_passed) VALUES(1,1,$1,$2,true)`, now, passedDeadline)
	require.NoError(t, err)
	days := 60
	err = repo.SetAssessmentDays(ctx, 1, 1, &days)
	require.Equal(t, "GROUP_USAGE_HISTORY_UNAVAILABLE", infraerrors.Reason(err))
	got, err := repo.Usage(ctx, 1, 1, now.Add(-time.Hour))
	require.NoError(t, err)
	require.Nil(t, got.AssessmentDays)
	require.True(t, *got.AssessmentPassed)
	days = 30
	require.NoError(t, repo.SetAssessmentDays(ctx, 1, 1, &days))
	got, err = repo.Usage(ctx, 1, 1, now.Add(-time.Hour))
	require.NoError(t, err)
	require.True(t, *got.AssessmentPassed, "有效天数相同必须保留已通过结果")
	days = 0
	require.NoError(t, repo.SetAssessmentDays(ctx, 1, 1, &days))
	err = repo.SetAssessmentDays(ctx, 1, 1, nil)
	require.Equal(t, "GROUP_USAGE_HISTORY_UNAVAILABLE", infraerrors.Reason(err))
	require.NoError(t, repo.Restore(ctx, 1, 1, now))
	require.NoError(t, repo.SetAssessmentDays(ctx, 1, 1, nil))
}

func TestGroupUsagePolicyPostgresLateEventPromotesFailedAssessment(t *testing.T) {
	db := newGroupUsagePolicyPG(t)
	repo := NewGroupUsagePolicyRepository(db)
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	anchor := now.Add(-40 * 24 * time.Hour)
	_, err := db.Exec(`UPDATE settings SET value=jsonb_build_object('enabled',true,'assessment_days',30,'threshold_m',0.0001,'enabled_at',$1::timestamptz)::text WHERE key='group_usage_policy:1'`, anchor)
	require.NoError(t, err)
	deadline := anchor.Add(30 * 24 * time.Hour)
	require.NoError(t, repo.SaveAssessment(ctx, 1, 1, deadline, false))
	got, err := repo.Usage(ctx, 1, 1, anchor)
	require.NoError(t, err)
	require.False(t, *got.AssessmentPassed)
	_, err = db.Exec(`INSERT INTO usage_logs VALUES(1,1,1,$1,100,0,0,0)`, deadline.Add(-time.Minute))
	require.NoError(t, err)
	got, err = repo.Usage(ctx, 1, 1, anchor)
	require.NoError(t, err)
	require.True(t, *got.AssessmentPassed)
	require.NoError(t, repo.SaveAssessment(ctx, 1, 1, deadline, false))
	require.NoError(t, repo.Restore(ctx, 1, 1, now))
	_, err = db.Exec(`INSERT INTO usage_logs VALUES(2,1,1,$1,100,0,0,0)`, deadline.Add(-time.Minute))
	require.NoError(t, err)
	got, err = repo.Usage(ctx, 1, 1, anchor)
	require.NoError(t, err)
	require.Nil(t, got.AssessmentPassed, "旧轮迟到用量不得覆盖新恢复考核")
}

func TestGroupUsagePolicyPostgresAssessmentWaitsLateCommittedEvent(t *testing.T) {
	db := newGroupUsagePolicyPG(t)
	repo := NewGroupUsagePolicyRepository(db)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	now := time.Now().UTC().Truncate(time.Microsecond)
	anchor, deadline := now.Add(-40*24*time.Hour), now.Add(-10*24*time.Hour)
	_, err := db.Exec(`UPDATE settings SET value=jsonb_build_object('enabled',true,'assessment_days',30,'threshold_m',0.0001,'enabled_at',$1::timestamptz)::text WHERE key='group_usage_policy:1'`, anchor)
	require.NoError(t, err)
	require.NoError(t, repo.SaveAssessment(ctx, 1, 1, deadline, false))
	late, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer late.Rollback()
	_, err = late.ExecContext(ctx, `INSERT INTO usage_logs VALUES(1,1,1,$1,100,0,0,0)`, deadline.Add(-time.Second))
	require.NoError(t, err)
	finished := make(chan error, 1)
	go func() { finished <- repo.SaveAssessment(ctx, 1, 1, deadline, false) }()
	require.Eventually(t, func() bool {
		var waiting bool
		err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_locks WHERE locktype='transactionid' AND NOT granted)`).Scan(&waiting)
		return err == nil && waiting
	}, 3*time.Second, 5*time.Millisecond)
	require.NoError(t, late.Commit())
	require.NoError(t, <-finished)
	got, err := repo.Usage(ctx, 1, 1, anchor)
	require.NoError(t, err)
	require.True(t, *got.AssessmentPassed)
}

func TestGroupUsagePolicyPostgresStaleConfigCannotRegressAnchor(t *testing.T) {
	db := newGroupUsagePolicyPG(t)
	repo := NewGroupUsagePolicyRepository(db).(*groupUsagePolicyRepository)
	ctx := context.Background()
	cfg := service.DefaultGroupUsagePolicyConfig()
	cfg.Enabled = true
	first, err := repo.SaveConfig(ctx, 1, cfg)
	require.NoError(t, err)
	stale := first
	cfg.ThresholdM++
	second, err := repo.SaveConfig(ctx, 1, cfg)
	require.NoError(t, err)
	stale.QualifiedRate = 0.4
	last, err := repo.SaveConfig(ctx, 1, stale)
	require.NoError(t, err)
	require.False(t, last.EnabledAt.Before(*second.EnabledAt))
	require.False(t, last.EnabledAt.Equal(*first.EnabledAt), "回退定义也必须创建新起点，不能复用旧请求的起点")
}
