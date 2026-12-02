package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestAccountListStatsQueryCommitsBeforeKnownZero(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	r := newUsageLogRepositoryWithSQL(nil, db)
	from, until := time.Now().Add(-time.Hour), time.Now()
	mock.ExpectBegin()
	mock.ExpectExec("SET LOCAL statement_timeout='4000ms'").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("SET LOCAL work_mem='8MB'").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT account_id, COUNT`).WithArgs(sqlmock.AnyArg(), from, until).
		WillReturnRows(sqlmock.NewRows([]string{"account_id", "requests", "tokens", "cost", "standard_cost", "user_cost"}).AddRow(1, 3, 40, 6.0, 4.0, 2.0))
	mock.ExpectCommit()
	got, err := r.GetAccountListStatsBatch(context.Background(), []int64{1, 2}, from, until)
	require.NoError(t, err)
	require.Equal(t, int64(3), got[1].Requests)
	require.Equal(t, 6.0, got[1].Cost)
	require.Equal(t, 4.0, got[1].StandardCost)
	require.Equal(t, 2.0, got[1].UserCost)
	require.Zero(t, got[2].Requests)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestAccountListStatsQueryFailureNeverReturnsZero(t *testing.T) {
	for _, stage := range []string{"query", "rows", "commit"} {
		t.Run(stage, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			r := newUsageLogRepositoryWithSQL(nil, db)
			failure := errors.New("fixture statistics failure")
			mock.ExpectBegin()
			mock.ExpectExec("SET LOCAL statement_timeout").WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectExec("SET LOCAL work_mem").WillReturnResult(sqlmock.NewResult(0, 0))
			query := mock.ExpectQuery(`SELECT account_id, COUNT`)
			if stage == "query" {
				query.WillReturnError(failure)
			} else {
				rows := sqlmock.NewRows([]string{"account_id", "requests", "tokens", "cost", "standard_cost", "user_cost"})
				if stage == "rows" {
					rows.AddRow(1, 1, 1, 1, 1, 1).RowError(0, failure)
				}
				query.WillReturnRows(rows)
			}
			if stage == "commit" {
				mock.ExpectCommit().WillReturnError(failure)
			} else {
				mock.ExpectRollback()
			}
			got, err := r.GetAccountListStatsBatch(context.Background(), []int64{1}, time.Time{}, time.Now())
			require.ErrorIs(t, err, failure)
			require.Nil(t, got)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
