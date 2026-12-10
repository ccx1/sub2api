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
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func expectGroupUsagePolicyConfigLock(mock sqlmock.Sqlmock) {
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(`SET LOCAL lock_timeout = '5s'`)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(regexp.QuoteMeta(groupUsagePolicyConfigLockSQL)).WithArgs(int64(2)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(regexp.QuoteMeta(groupUsagePolicyConfigGroupSQL)).WithArgs(int64(2)).
		WillReturnRows(sqlmock.NewRows([]string{"rate_multiplier"}).AddRow(1.0))
}

func TestGroupUsagePolicyRepositorySaveConfigAtomic(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		db, mock := newSQLMock(t)
		cfg := service.DefaultGroupUsagePolicyConfig()
		cfg.Enabled = enabled
		expectGroupUsagePolicyConfigLock(mock)
		mock.ExpectQuery(regexp.QuoteMeta(groupUsagePolicyPreviousConfigSQL)).WithArgs("group_usage_policy:2").WillReturnError(sql.ErrNoRows)
		mock.ExpectExec(regexp.QuoteMeta(groupUsagePolicyConfigSQL)).WithArgs("group_usage_policy:2", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
		if enabled {
			mock.ExpectExec(regexp.QuoteMeta(groupUsagePolicyBackfillSQL)).WithArgs(int64(2), sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
		}
		mock.ExpectCommit()
		persisted, err := NewGroupUsagePolicyRepository(db).(*groupUsagePolicyRepository).SaveConfig(context.Background(), 2, cfg)
		require.NoError(t, err)
		if enabled {
			require.NotNil(t, persisted.EnabledAt)
			require.Zero(t, persisted.EnabledAt.Nanosecond()%1000)
		}
		require.NoError(t, mock.ExpectationsWereMet())
	}
}

func TestGroupUsagePolicyRepositorySaveConfigDerivesAnchorUnderLock(t *testing.T) {
	for _, changed := range []bool{false, true} {
		db, mock := newSQLMock(t)
		previous := service.DefaultGroupUsagePolicyConfig()
		anchor := time.Now().Add(-time.Hour).UTC().Truncate(time.Microsecond)
		previous.Enabled, previous.EnabledAt = true, &anchor
		cfg := previous
		stale := anchor.Add(-24 * time.Hour)
		cfg.EnabledAt, cfg.QualifiedRate = &stale, 0.4
		if changed {
			cfg.ThresholdM++
		}
		expectGroupUsagePolicyConfigLock(mock)
		raw, _ := json.Marshal(previous)
		mock.ExpectQuery(regexp.QuoteMeta(groupUsagePolicyPreviousConfigSQL)).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(string(raw)))
		mock.ExpectExec(regexp.QuoteMeta(groupUsagePolicyConfigSQL)).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec(regexp.QuoteMeta(groupUsagePolicyBackfillSQL)).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		got, err := NewGroupUsagePolicyRepository(db).(*groupUsagePolicyRepository).SaveConfig(context.Background(), 2, cfg)
		require.NoError(t, err)
		if changed {
			require.True(t, got.EnabledAt.After(anchor))
		} else {
			require.True(t, got.EnabledAt.Equal(anchor))
		}
		require.NoError(t, mock.ExpectationsWereMet())
	}
}

func TestGroupUsagePolicyRepositorySaveConfigRollsBack(t *testing.T) {
	for _, stage := range []string{"timeout", "group lock", "missing group", "previous", "setting", "backfill"} {
		t.Run(stage, func(t *testing.T) {
			db, mock := newSQLMock(t)
			cfg := service.DefaultGroupUsagePolicyConfig()
			cfg.Enabled = true
			want := errors.New("operation failed")
			mock.ExpectBegin()
			if stage == "timeout" {
				mock.ExpectExec(`SET LOCAL`).WillReturnError(want)
			} else {
				mock.ExpectExec(`SET LOCAL`).WillReturnResult(sqlmock.NewResult(0, 0))
				if stage == "group lock" {
					mock.ExpectExec(regexp.QuoteMeta(groupUsagePolicyConfigLockSQL)).WillReturnError(want)
				} else {
					want = expectGroupUsagePolicyConfigFailure(mock, stage, want)
				}
			}
			mock.ExpectRollback()
			_, err := NewGroupUsagePolicyRepository(db).(*groupUsagePolicyRepository).SaveConfig(context.Background(), 2, cfg)
			require.ErrorIs(t, err, want)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func expectGroupUsagePolicyConfigFailure(mock sqlmock.Sqlmock, stage string, want error) error {
	mock.ExpectExec(regexp.QuoteMeta(groupUsagePolicyConfigLockSQL)).WillReturnResult(sqlmock.NewResult(0, 0))
	group := mock.ExpectQuery(regexp.QuoteMeta(groupUsagePolicyConfigGroupSQL))
	if stage == "missing group" {
		group.WillReturnError(sql.ErrNoRows)
		return service.ErrGroupNotFound
	}
	group.WillReturnRows(sqlmock.NewRows([]string{"rate_multiplier"}).AddRow(1))
	previous := mock.ExpectQuery(regexp.QuoteMeta(groupUsagePolicyPreviousConfigSQL))
	if stage == "previous" {
		previous.WillReturnError(want)
		return want
	}
	previous.WillReturnError(sql.ErrNoRows)
	setting := mock.ExpectExec(regexp.QuoteMeta(groupUsagePolicyConfigSQL))
	if stage == "setting" {
		setting.WillReturnError(want)
	} else {
		setting.WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec(regexp.QuoteMeta(groupUsagePolicyBackfillSQL)).WillReturnError(want)
	}
	return want
}
