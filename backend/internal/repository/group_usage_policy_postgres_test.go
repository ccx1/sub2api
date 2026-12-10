//go:build unit

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func newGroupUsagePolicyPG(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("GROUP_USAGE_POLICY_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("GROUP_USAGE_POLICY_TEST_POSTGRES_URL is not set; isolated PostgreSQL required")
	}
	parsed, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", parsed.Hostname())
	require.Equal(t, "/codex_group_usage_policy_test", parsed.Path)
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	require.NoError(t, admin.PingContext(context.Background()))
	schema := fmt.Sprintf("group_usage_policy_%d", time.Now().UnixNano())
	_, err = admin.Exec(`CREATE SCHEMA ` + pq.QuoteIdentifier(schema))
	require.NoError(t, err)
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	db, err := sql.Open("postgres", parsed.String())
	require.NoError(t, err)
	t.Cleanup(func() {
		db.Close()
		_, cleanupErr := admin.Exec(`DROP SCHEMA ` + pq.QuoteIdentifier(schema) + ` CASCADE`)
		require.NoError(t, cleanupErr)
		admin.Close()
	})
	_, err = db.Exec(groupUsagePolicyPGDDL)
	require.NoError(t, err)
	migration, err := migrations.FS.ReadFile("331_group_usage_policy.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(migration))
	require.NoError(t, err)
	return db
}

const groupUsagePolicyPGDDL = `
CREATE TABLE users(id BIGINT PRIMARY KEY, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), deleted_at TIMESTAMPTZ);
CREATE TABLE groups(id BIGINT PRIMARY KEY, deleted_at TIMESTAMPTZ, rate_multiplier NUMERIC NOT NULL DEFAULT 1);
CREATE TABLE settings(key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW());
CREATE TABLE usage_logs(id BIGINT PRIMARY KEY, user_id BIGINT NOT NULL REFERENCES users(id), group_id BIGINT REFERENCES groups(id),
 created_at TIMESTAMPTZ NOT NULL, input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0,
 cache_creation_tokens INTEGER NOT NULL DEFAULT 0, cache_read_tokens INTEGER NOT NULL DEFAULT 0);
INSERT INTO users(id,created_at) VALUES(1,NOW()-INTERVAL '1 year'),(2,NOW()-INTERVAL '1 year');
INSERT INTO groups(id) VALUES(1),(2);
INSERT INTO settings(key,value) VALUES('group_usage_policy:1','{"enabled":true,"assessment_days":0}'),('group_usage_policy:2','{"enabled":false}');`

func TestGroupUsagePolicyPostgresTriggerPreservesHistoryAndAtomicity(t *testing.T) {
	db := newGroupUsagePolicyPG(t)
	repo := NewGroupUsagePolicyRepository(db)
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	for _, row := range []struct{ id, group, tokens int64 }{{1, 1, 2_000_000_000}, {2, 1, 0}, {3, 2, 100}} {
		_, err := db.Exec(`INSERT INTO usage_logs VALUES($1,1,$2,$3,$4,$4,$4,$4)`, row.id, row.group, now, row.tokens)
		require.NoError(t, err)
	}
	got, err := repo.Usage(ctx, 1, 1, now)
	require.NoError(t, err)
	require.Equal(t, int64(8_000_000_000), got.Tokens)
	require.True(t, now.Equal(*got.LastUsedAt))
	_, err = db.Exec(`DELETE FROM usage_logs`)
	require.NoError(t, err)
	got, err = repo.Usage(ctx, 1, 1, now)
	require.NoError(t, err)
	require.Equal(t, int64(8_000_000_000), got.Tokens)
	other, err := repo.Usage(ctx, 1, 2, now)
	require.NoError(t, err)
	require.Zero(t, other.Tokens)
	require.Nil(t, other.LastUsedAt)
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	_, err = tx.Exec(`INSERT INTO usage_logs VALUES(4,2,1,$1,1,1,1,1)`, now)
	require.NoError(t, err)
	require.NoError(t, tx.Rollback())
	rolledBack, err := repo.Usage(ctx, 2, 1, now)
	require.NoError(t, err)
	require.Zero(t, rolledBack.Tokens)
	require.Nil(t, rolledBack.LastUsedAt)
}

func TestGroupUsagePolicyPostgresBackfillRestoreAndBoundaries(t *testing.T) {
	db := newGroupUsagePolicyPG(t)
	repo := NewGroupUsagePolicyRepository(db)
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	since, restored := now.Add(-24*time.Hour), now.Add(-time.Hour)
	for id, at := range []time.Time{since.Add(-time.Microsecond), since, now.Add(-time.Minute)} {
		_, err := db.Exec(`INSERT INTO usage_logs VALUES($1,1,2,$2,100,0,0,0)`, id+1, at)
		require.NoError(t, err)
	}
	require.NoError(t, repo.Restore(ctx, 1, 2, restored))
	require.NoError(t, repo.Backfill(ctx, 2, since))
	require.NoError(t, repo.Backfill(ctx, 2, since))
	got, err := repo.Usage(ctx, 1, 2, since)
	require.NoError(t, err)
	require.Equal(t, int64(200), got.Tokens)
	require.True(t, restored.Equal(*got.RestoredAt))
	require.True(t, now.Add(-time.Minute).Equal(*got.LastUsedAt))
	got, err = repo.Usage(ctx, 1, 2, since.Add(time.Microsecond))
	require.NoError(t, err)
	require.Equal(t, int64(100), got.Tokens)
	require.NoError(t, repo.Restore(ctx, 1, 2, restored.Add(-time.Minute)))
	got, err = repo.Usage(ctx, 1, 2, since)
	require.NoError(t, err)
	require.True(t, restored.Equal(*got.RestoredAt))
	_, err = db.Exec(`UPDATE users SET deleted_at=NOW() WHERE id=1`)
	require.NoError(t, err)
	_, err = repo.Usage(ctx, 1, 2, since)
	require.ErrorIs(t, err, service.ErrUserNotFound)
	require.ErrorIs(t, repo.Restore(ctx, 1, 2, now), service.ErrUserNotFound)
	require.ErrorIs(t, repo.Restore(ctx, 2, 99, now), service.ErrGroupNotFound)
}

func TestGroupUsagePolicyPostgresPrunesEventsButKeepsLatestActivity(t *testing.T) {
	db := newGroupUsagePolicyPG(t)
	repo := NewGroupUsagePolicyRepository(db)
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	_, err := db.Exec(`INSERT INTO usage_logs VALUES(1,1,1,$1,1,0,0,0)`, now.Add(-366*24*time.Hour))
	require.NoError(t, err)
	var count int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM group_usage_policy_events`).Scan(&count))
	require.Zero(t, count)
	for id, at := range []time.Time{now, now.Add(-time.Hour)} {
		_, err = db.Exec(`INSERT INTO usage_logs VALUES($1,1,1,$2,10,0,0,0)`, id+2, at)
		require.NoError(t, err)
	}
	got, err := repo.Usage(ctx, 1, 1, now.Add(-24*time.Hour))
	require.NoError(t, err)
	require.Equal(t, int64(20), got.Tokens)
	require.True(t, now.Equal(*got.LastUsedAt))
}

func TestGroupUsagePolicyPostgresAssessmentOverrideAndStaleSave(t *testing.T) {
	db := newGroupUsagePolicyPG(t)
	repo := NewGroupUsagePolicyRepository(db)
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	anchor := now.Add(-40 * 24 * time.Hour)
	_, err := db.Exec(`UPDATE settings SET value=jsonb_build_object('enabled',true,'assessment_days',30,'threshold_m',0.0001,'enabled_at',$1::timestamptz)::text WHERE key='group_usage_policy:1'`, anchor)
	require.NoError(t, err)
	deadline := anchor.Add(30 * 24 * time.Hour)
	_, err = db.Exec(`INSERT INTO usage_logs VALUES(1,1,1,$1,100,0,0,0)`, deadline.Add(-time.Minute))
	require.NoError(t, err)
	require.NoError(t, repo.SaveAssessment(ctx, 1, 1, deadline, true))
	require.NoError(t, repo.SaveAssessment(ctx, 1, 1, deadline, false))
	got, err := repo.Usage(ctx, 1, 1, anchor)
	require.NoError(t, err)
	require.True(t, *got.AssessmentPassed)
	days := 20
	require.NoError(t, repo.SetAssessmentDays(ctx, 1, 1, &days))
	err = repo.SaveAssessment(ctx, 1, 1, deadline, false)
	require.Equal(t, "GROUP_USAGE_POLICY_CHANGED", infraerrors.Reason(err))
	got, err = repo.Usage(ctx, 1, 1, anchor)
	require.NoError(t, err)
	require.Equal(t, days, *got.AssessmentDays)
	require.Nil(t, got.AssessmentPassed)
	deadline = anchor.Add(20 * 24 * time.Hour)
	require.NoError(t, repo.SaveAssessment(ctx, 1, 1, deadline, false))
	require.NoError(t, repo.Restore(ctx, 1, 1, now))
	err = repo.SaveAssessment(ctx, 1, 1, deadline, true)
	require.Equal(t, "GROUP_USAGE_POLICY_CHANGED", infraerrors.Reason(err))
	got, err = repo.Usage(ctx, 1, 1, anchor)
	require.NoError(t, err)
	require.Equal(t, days, *got.AssessmentDays)
	require.Nil(t, got.AssessedDeadline)
	require.Nil(t, got.AssessmentPassed)
	other, err := repo.Usage(ctx, 2, 1, anchor)
	require.NoError(t, err)
	require.Nil(t, other.AssessmentDays)
	require.NoError(t, repo.SetAssessmentDays(ctx, 1, 1, nil))
	got, err = repo.Usage(ctx, 1, 1, anchor)
	require.NoError(t, err)
	require.Nil(t, got.AssessmentDays)
	future := now.Add(30 * 24 * time.Hour)
	err = repo.SaveAssessment(ctx, 1, 1, future, true)
	require.Equal(t, "GROUP_USAGE_POLICY_CHANGED", infraerrors.Reason(err))
}

func TestGroupUsagePolicyPostgresSaveConfigBackfillsAtomically(t *testing.T) {
	db := newGroupUsagePolicyPG(t)
	repo := NewGroupUsagePolicyRepository(db).(*groupUsagePolicyRepository)
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	_, err := db.Exec(`INSERT INTO usage_logs VALUES(1,1,2,$1,100,0,0,0)`, now.Add(-24*time.Hour))
	require.NoError(t, err)
	cfg := service.DefaultGroupUsagePolicyConfig()
	cfg.Enabled, cfg.EnabledAt = true, &now
	_, err = repo.SaveConfig(ctx, 2, cfg)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO usage_logs VALUES(2,1,2,$1,50,0,0,0)`, now)
	require.NoError(t, err)
	got, err := repo.Usage(ctx, 1, 2, now.Add(-48*time.Hour))
	require.NoError(t, err)
	require.Equal(t, int64(150), got.Tokens)
	_, err = db.Exec(`ALTER TABLE group_usage_policy_activity ADD CONSTRAINT reject_backfill CHECK(false) NOT VALID`)
	require.NoError(t, err)
	cfg.ThresholdM++
	_, err = repo.SaveConfig(ctx, 2, cfg)
	require.Error(t, err)
	var threshold float64
	require.NoError(t, db.QueryRow(`SELECT (value::jsonb->>'threshold_m')::float FROM settings WHERE key='group_usage_policy:2'`).Scan(&threshold))
	require.Equal(t, cfg.ThresholdM-1, threshold)
}

func TestGroupUsagePolicyPostgresUnresolvedAssessmentKeepsOldEvidence(t *testing.T) {
	db := newGroupUsagePolicyPG(t)
	repo := NewGroupUsagePolicyRepository(db)
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	anchor := now.Add(-400 * 24 * time.Hour)
	_, err := db.Exec(`UPDATE users SET created_at=$1 WHERE id=1`, anchor.Add(-100*24*time.Hour))
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE settings SET value=jsonb_build_object('enabled',true,'assessment_days',10,'threshold_m',0.0001,'enabled_at',$1::timestamptz)::text WHERE key='group_usage_policy:1'`, anchor)
	require.NoError(t, err)
	deadline := anchor.Add(10 * 24 * time.Hour)
	for id, at := range []time.Time{deadline.Add(-time.Hour), deadline, now} {
		_, err = db.Exec(`INSERT INTO usage_logs VALUES($1,1,1,$2,100,0,0,0)`, id+1, at)
		require.NoError(t, err)
	}
	tokens, err := repo.WindowTokens(ctx, 1, 1, deadline.Add(-24*time.Hour), deadline)
	require.NoError(t, err)
	require.Equal(t, int64(100), tokens, "未决考核证据保留，截止时刻事件不进入考核窗口")
	require.NoError(t, repo.SaveAssessment(ctx, 1, 1, deadline, true))
	_, err = db.Exec(`INSERT INTO usage_logs VALUES(4,1,1,$1,10,0,0,0)`, now)
	require.NoError(t, err)
	tokens, err = repo.WindowTokens(ctx, 1, 1, deadline.Add(-24*time.Hour), deadline)
	require.Equal(t, "GROUP_USAGE_HISTORY_UNAVAILABLE", infraerrors.Reason(err))
	got, err := repo.Usage(ctx, 1, 1, now.Add(-24*time.Hour))
	require.NoError(t, err)
	require.True(t, *got.AssessmentPassed)
}
