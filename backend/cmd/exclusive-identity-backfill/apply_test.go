package main

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestDryRunNeverStartsWriteTransaction(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectQuery(scanSQL).WillReturnRows(scanRows([]accountRecord{identityFixture(1, "first")}))
	report, err := executeBackfill(t.Context(), db, false)
	require.NoError(t, err)
	require.Equal(t, "preview", report.Mode)
	require.Equal(t, "eligible", report.Accounts[0].Status)
	require.NoError(t, mock.ExpectationsWereMet())
}

func expectIdentityWrite(mock sqlmock.Sqlmock, a accountRecord, unique bool) {
	mock.ExpectExec("SAVEPOINT identity_backfill_item").WillReturnResult(sqlmock.NewResult(0, 0))
	write := mock.ExpectExec(updateSQL).WithArgs(a.id, a.parsed, a.owner.Int64)
	if unique {
		write.WillReturnError(&pq.Error{Code: "23505", Detail: "private database detail"})
		mock.ExpectExec("ROLLBACK TO SAVEPOINT identity_backfill_item").WillReturnResult(sqlmock.NewResult(0, 0))
	} else {
		write.WillReturnResult(sqlmock.NewResult(0, 1))
	}
	mock.ExpectExec("RELEASE SAVEPOINT identity_backfill_item").WillReturnResult(sqlmock.NewResult(0, 0))
}

func TestApplyOnlyWritesUnchangedMissingIdentities(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	require.NoError(t, err)
	defer db.Close()
	original := []accountRecord{identityFixture(1, "first"), identityFixture(2, "duplicate"), identityFixture(3, "duplicate"),
		identityFixture(4, "manual"), identityFixture(5, "missing"), identityFixture(6, "changed"), identityFixture(7, "conflict")}
	original[3].source, original[3].identity = "admin", original[3].parsed
	original[4].credentials, original[4].parsed = `{}`, ""
	current := append([]accountRecord(nil), original...)
	current[5].status = "inactive"
	mock.ExpectQuery(scanSQL).WillReturnRows(scanRows(original))
	mock.ExpectBegin()
	mock.ExpectExec(lockSQL).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(scanSQL).WillReturnRows(scanRows(current))
	expectIdentityWrite(mock, current[0], false)
	expectIdentityWrite(mock, current[6], true)
	mock.ExpectCommit()
	report, err := executeBackfill(context.Background(), db, true)
	require.NoError(t, err)
	for i, expected := range []string{"applied", "duplicate", "duplicate", "existing_admin", "identity_missing", "skipped_changed", "skipped_unique_conflict"} {
		require.Equal(t, expected, report.Accounts[i].Status)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestApplyRescansNewDuplicatesAndCredentialChanges(t *testing.T) {
	for _, change := range []string{"new_duplicate", "credentials", "owner", "admin"} {
		t.Run(change, func(t *testing.T) {
			db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
			require.NoError(t, err)
			defer db.Close()
			a := identityFixture(1, "first")
			current := []accountRecord{a}
			expected := "skipped_changed"
			switch change {
			case "new_duplicate":
				current = append(current, identityFixture(2, "first"))
				expected = "duplicate"
			case "credentials":
				current[0] = identityFixture(1, "rotated-upstream")
			case "owner":
				current[0].owner.Int64 = 2
			case "admin":
				current[0].source, current[0].identity = "admin", a.parsed
				expected = "existing_admin"
			}
			mock.ExpectQuery(scanSQL).WillReturnRows(scanRows([]accountRecord{a}))
			mock.ExpectBegin()
			mock.ExpectExec(lockSQL).WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectQuery(scanSQL).WillReturnRows(scanRows(current))
			mock.ExpectCommit()
			report, err := executeBackfill(t.Context(), db, true)
			require.NoError(t, err)
			require.Equal(t, expected, report.Accounts[0].Status)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestApplyUnexpectedFailureRollsBackWholeTransactionWithoutLeakingDetail(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	require.NoError(t, err)
	defer db.Close()
	a := identityFixture(1, "first")
	mock.ExpectQuery(scanSQL).WillReturnRows(scanRows([]accountRecord{a}))
	mock.ExpectBegin()
	mock.ExpectExec(lockSQL).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(scanSQL).WillReturnRows(scanRows([]accountRecord{a}))
	mock.ExpectExec("SAVEPOINT identity_backfill_item").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(updateSQL).WithArgs(a.id, a.parsed, a.owner.Int64).WillReturnError(errors.New("credential-sensitive database error"))
	mock.ExpectRollback()
	report, err := executeBackfill(t.Context(), db, true)
	require.Nil(t, report)
	require.EqualError(t, err, "identity apply failed; no changes committed")
	require.NoError(t, mock.ExpectationsWereMet())
}
