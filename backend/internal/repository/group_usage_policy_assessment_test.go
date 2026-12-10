//go:build unit

package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGroupUsagePolicyRepositoryWindowTokens(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := NewGroupUsagePolicyRepository(db)
	from, to := time.Now().Add(-time.Hour), time.Now()
	for _, retained := range []bool{true, false} {
		mock.ExpectQuery(regexp.QuoteMeta(groupUsagePolicyWindowSQL)).WithArgs(int64(1), int64(2), from, to).
			WillReturnRows(sqlmock.NewRows([]string{"tokens", "retained"}).AddRow(int64(4_000_000_000), retained))
		tokens, err := repo.WindowTokens(context.Background(), 1, 2, from, to)
		if retained {
			require.NoError(t, err)
			require.Equal(t, int64(4_000_000_000), tokens)
		} else {
			require.Equal(t, "GROUP_USAGE_HISTORY_UNAVAILABLE", infraerrors.Reason(err))
		}
	}
	mock.ExpectQuery(regexp.QuoteMeta(groupUsagePolicyWindowSQL)).WillReturnError(sql.ErrNoRows)
	_, err := repo.WindowTokens(context.Background(), 1, 2, from, to)
	require.ErrorIs(t, err, service.ErrUserNotFound)
	want := errors.New("query failed")
	mock.ExpectQuery(regexp.QuoteMeta(groupUsagePolicyWindowSQL)).WillReturnError(want)
	_, err = repo.WindowTokens(context.Background(), 1, 2, from, to)
	require.ErrorIs(t, err, want)
	require.NoError(t, mock.ExpectationsWereMet())
}

func expectGroupUsagePolicyActivity(mock sqlmock.Sqlmock, p lockedGroupUsagePolicy) {
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(groupUsagePolicyAssessmentLockSQL)).WithArgs(int64(2)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(regexp.QuoteMeta(groupUsagePolicyEnsureActivitySQL)).WithArgs(int64(1), int64(2)).
		WillReturnRows(sqlmock.NewRows([]string{"user_exists", "group_exists"}).AddRow(true, true))
	raw, _ := json.Marshal(p.config)
	mock.ExpectQuery(regexp.QuoteMeta(groupUsagePolicyLockedActivitySQL)).WithArgs(int64(1), int64(2)).
		WillReturnRows(sqlmock.NewRows([]string{"days", "deadline", "passed", "restored", "pruned", "created", "value"}).
			AddRow(p.assessmentDays, p.assessedDeadline, p.assessmentPassed, p.restoredAt, p.prunedAt, p.userCreatedAt, string(raw)))
}

func policyAssessmentFixture() lockedGroupUsagePolicy {
	anchor := time.Now().UTC().Add(-40 * 24 * time.Hour).Truncate(time.Microsecond)
	cfg := service.DefaultGroupUsagePolicyConfig()
	cfg.Enabled, cfg.EnabledAt, cfg.ThresholdM = true, &anchor, 0.0001
	return lockedGroupUsagePolicy{config: cfg, userCreatedAt: anchor.Add(-time.Hour)}
}

func TestGroupUsagePolicyRepositorySaveAssessmentUsesLatestLedger(t *testing.T) {
	for _, tokens := range []int64{0, 100} {
		db, mock := newSQLMock(t)
		p := policyAssessmentFixture()
		deadline := p.deadline(nil)
		expectGroupUsagePolicyActivity(mock, p)
		mock.ExpectQuery(regexp.QuoteMeta(groupUsagePolicyWindowSQL)).WithArgs(int64(1), int64(2), deadline.Add(-30*24*time.Hour), deadline).
			WillReturnRows(sqlmock.NewRows([]string{"tokens", "retained"}).AddRow(tokens, true))
		mock.ExpectExec(regexp.QuoteMeta(groupUsagePolicyAssessmentSQL)).WithArgs(int64(1), int64(2), deadline, tokens >= 100).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		require.NoError(t, NewGroupUsagePolicyRepository(db).SaveAssessment(context.Background(), 1, 2, deadline, tokens == 0))
		require.NoError(t, mock.ExpectationsWereMet())
	}
}

func TestGroupUsagePolicyRepositorySaveAssessmentPreservesPassedAndRejectsStale(t *testing.T) {
	db, mock := newSQLMock(t)
	p := policyAssessmentFixture()
	deadline, passed := p.deadline(nil), true
	p.assessedDeadline, p.assessmentPassed = &deadline, &passed
	expectGroupUsagePolicyActivity(mock, p)
	mock.ExpectCommit()
	require.NoError(t, NewGroupUsagePolicyRepository(db).SaveAssessment(context.Background(), 1, 2, deadline, false))
	expectGroupUsagePolicyActivity(mock, p)
	mock.ExpectRollback()
	err := NewGroupUsagePolicyRepository(db).SaveAssessment(context.Background(), 1, 2, deadline.Add(-time.Hour), false)
	require.Equal(t, "GROUP_USAGE_POLICY_CHANGED", infraerrors.Reason(err))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGroupUsagePolicyRepositorySetAssessmentDays(t *testing.T) {
	zero, positive, inherited := 0, 20, 30
	for _, days := range []*int{nil, &zero, &positive, &inherited} {
		db, mock := newSQLMock(t)
		p := policyAssessmentFixture()
		expectGroupUsagePolicyActivity(mock, p)
		unchanged := p.effectiveDays(days) == p.effectiveDays(nil)
		mock.ExpectExec(regexp.QuoteMeta(groupUsagePolicyAssessmentDaysSQL)).WithArgs(int64(1), int64(2), days, unchanged).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		require.NoError(t, NewGroupUsagePolicyRepository(db).SetAssessmentDays(context.Background(), 1, 2, days))
		require.NoError(t, mock.ExpectationsWereMet())
	}
}

func TestGroupUsagePolicyRepositorySetAssessmentDaysRejectsMissingHistory(t *testing.T) {
	db, mock := newSQLMock(t)
	p := policyAssessmentFixture()
	anchor, pruned := time.Now().UTC().Add(-500*24*time.Hour), time.Now().UTC()
	p.config.EnabledAt, p.userCreatedAt, p.prunedAt = &anchor, anchor.Add(-time.Hour), &pruned
	days := 60
	expectGroupUsagePolicyActivity(mock, p)
	mock.ExpectRollback()
	err := NewGroupUsagePolicyRepository(db).SetAssessmentDays(context.Background(), 1, 2, &days)
	require.Equal(t, "GROUP_USAGE_HISTORY_UNAVAILABLE", infraerrors.Reason(err))
	for _, invalid := range []int{-1, 3651} {
		err := NewGroupUsagePolicyRepository(db).SetAssessmentDays(context.Background(), 1, 2, &invalid)
		require.Equal(t, "INVALID_ASSESSMENT_DAYS", infraerrors.Reason(err))
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGroupUsagePolicyRepositoryActivityRejectsMissingEntities(t *testing.T) {
	for _, userExists := range []bool{false, true} {
		db, mock := newSQLMock(t)
		mock.ExpectBegin()
		mock.ExpectExec(regexp.QuoteMeta(groupUsagePolicyAssessmentLockSQL)).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectQuery(regexp.QuoteMeta(groupUsagePolicyEnsureActivitySQL)).
			WillReturnRows(sqlmock.NewRows([]string{"user_exists", "group_exists"}).AddRow(userExists, false))
		mock.ExpectRollback()
		err := NewGroupUsagePolicyRepository(db).SetAssessmentDays(context.Background(), 1, 2, nil)
		if userExists {
			require.ErrorIs(t, err, service.ErrGroupNotFound)
		} else {
			require.ErrorIs(t, err, service.ErrUserNotFound)
		}
		require.NoError(t, mock.ExpectationsWereMet())
	}
}
