//go:build unit

package repository

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGroupUsagePolicyRepositoryUsage(t *testing.T) {
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	used, restored, since := created.Add(time.Hour), created.Add(2*time.Hour), created.Add(-time.Hour)
	for _, active := range []bool{false, true} {
		t.Run(map[bool]string{false: "no history", true: "existing history"}[active], func(t *testing.T) {
			db, mock := newSQLMock(t)
			rows := sqlmock.NewRows([]string{"tokens", "last_used_at", "restored_at", "created_at", "assessment_days", "assessed_deadline", "assessment_passed"})
			if active {
				rows.AddRow(int64(4_000_000_000), used, restored, created, 5, used, true)
			} else {
				rows.AddRow(int64(0), nil, nil, created, nil, nil, nil)
			}
			mock.ExpectQuery(regexp.QuoteMeta(groupUsagePolicyUsageSQL)).WithArgs(int64(1), int64(2), since).WillReturnRows(rows)
			got, err := NewGroupUsagePolicyRepository(db).Usage(context.Background(), 1, 2, since)
			require.NoError(t, err)
			require.Equal(t, created, got.UserCreatedAt)
			if active {
				require.Equal(t, int64(4_000_000_000), got.Tokens)
				require.Equal(t, &used, got.LastUsedAt)
				require.Equal(t, &restored, got.RestoredAt)
				require.Equal(t, 5, *got.AssessmentDays)
				require.Equal(t, &used, got.AssessedDeadline)
				require.True(t, *got.AssessmentPassed)
			} else {
				require.Zero(t, got.Tokens)
				require.Nil(t, got.LastUsedAt)
				require.Nil(t, got.RestoredAt)
				require.Nil(t, got.AssessmentDays)
				require.Nil(t, got.AssessedDeadline)
				require.Nil(t, got.AssessmentPassed)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestGroupUsagePolicyRepositoryUsageMissingUserAndDatabaseFailure(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := NewGroupUsagePolicyRepository(db)
	since := time.Now().UTC()
	mock.ExpectQuery(regexp.QuoteMeta(groupUsagePolicyUsageSQL)).WithArgs(int64(1), int64(2), since).
		WillReturnRows(sqlmock.NewRows([]string{"tokens", "last_used_at", "restored_at", "created_at"}))
	_, err := repo.Usage(context.Background(), 1, 2, since)
	require.ErrorIs(t, err, service.ErrUserNotFound)
	want := errors.New("database unavailable")
	mock.ExpectQuery(regexp.QuoteMeta(groupUsagePolicyUsageSQL)).WillReturnError(want)
	_, err = repo.Usage(context.Background(), 1, 2, since)
	require.ErrorIs(t, err, want)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGroupUsagePolicyRepositoryRestore(t *testing.T) {
	for _, tc := range []struct {
		name        string
		user, group bool
		want        error
	}{
		{"restore", true, true, nil},
		{"missing or deleted user", false, true, service.ErrUserNotFound},
		{"missing or deleted group", true, false, service.ErrGroupNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newSQLMock(t)
			at := time.Now().UTC()
			mock.ExpectQuery(regexp.QuoteMeta(groupUsagePolicyRestoreSQL)).WithArgs(int64(1), int64(2), at).
				WillReturnRows(sqlmock.NewRows([]string{"user_exists", "group_exists"}).AddRow(tc.user, tc.group))
			err := NewGroupUsagePolicyRepository(db).Restore(context.Background(), 1, 2, at)
			require.ErrorIs(t, err, tc.want)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestGroupUsagePolicyRepositoryRestoreDatabaseFailure(t *testing.T) {
	db, mock := newSQLMock(t)
	want := errors.New("write rejected")
	mock.ExpectQuery(regexp.QuoteMeta(groupUsagePolicyRestoreSQL)).WillReturnError(want)
	err := NewGroupUsagePolicyRepository(db).Restore(context.Background(), 1, 2, time.Now())
	require.ErrorIs(t, err, want)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGroupUsagePolicyRepositoryBackfill(t *testing.T) {
	db, mock := newSQLMock(t)
	since := time.Now().UTC().Add(-30 * 24 * time.Hour)
	mock.ExpectExec(regexp.QuoteMeta(groupUsagePolicyBackfillSQL)).WithArgs(int64(2), since).WillReturnResult(sqlmock.NewResult(0, 3))
	require.NoError(t, NewGroupUsagePolicyRepository(db).Backfill(context.Background(), 2, since))
	want := errors.New("backfill failed")
	mock.ExpectExec(regexp.QuoteMeta(groupUsagePolicyBackfillSQL)).WithArgs(int64(2), since).WillReturnError(want)
	require.ErrorIs(t, NewGroupUsagePolicyRepository(db).Backfill(context.Background(), 2, since), want)
	require.NoError(t, mock.ExpectationsWereMet())
}
