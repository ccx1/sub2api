package repository

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func vm2apiDeleteFixture(t *testing.T) (*vm2apiRepository, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return &vm2apiRepository{db: db}, mock
}

func expectVM2APIDeleteLocks(mock sqlmock.Sqlmock) {
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(vm2apiDeleteReferenceLocksSQL)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT id FROM vm2api_connections WHERE id=\$1 FOR UPDATE`).WithArgs("conn").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("conn"))
}

func expectVM2APIDeleteUnreferenced(mock sqlmock.Sqlmock) {
	for _, query := range []string{vm2apiDeleteAccountReferenceSQL, vm2apiDeleteBindingReferenceSQL} {
		mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs("conn").
			WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	}
}

func TestVM2APIDeleteConnectionPreservesAccountAndHistoricalReferences(t *testing.T) {
	for _, test := range []struct {
		name       string
		accountRef bool
	}{
		{name: "active account JSON reference", accountRef: true},
		{name: "binding including deleted tombstone"},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo, mock := vm2apiDeleteFixture(t)
			expectVM2APIDeleteLocks(mock)
			mock.ExpectQuery(regexp.QuoteMeta(vm2apiDeleteAccountReferenceSQL)).WithArgs("conn").
				WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(test.accountRef))
			if !test.accountRef {
				mock.ExpectQuery(regexp.QuoteMeta(vm2apiDeleteBindingReferenceSQL)).WithArgs("conn").
					WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
			}
			mock.ExpectRollback()
			require.ErrorIs(t, repo.DeleteConnection(context.Background(), "conn"), service.ErrVM2APIConnectionInUse)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestVM2APIDeleteConnectionProtectsSavedVMImportDefaults(t *testing.T) {
	for _, test := range []struct {
		name, raw string
		blocked   bool
	}{
		{name: "enabled VM default", raw: `{"enabled":true,"execution_mode":"vm2api","vm2api_connection_id":"conn"}`, blocked: true},
		{name: "normalized VM default", raw: `{"enabled":true,"execution_mode":" VM2API ","vm2api_connection_id":" conn "}`, blocked: true},
		{name: "disabled VM default", raw: `{"enabled":false,"execution_mode":"vm2api","vm2api_connection_id":"conn"}`, blocked: true},
		{name: "preserved selection while local", raw: `{"enabled":true,"execution_mode":"local","vm2api_connection_id":"conn"}`, blocked: true},
		{name: "no selected connection", raw: `{"enabled":true,"execution_mode":"local"}`},
		{name: "another connection", raw: `{"enabled":true,"execution_mode":"vm2api","vm2api_connection_id":"other"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo, mock := vm2apiDeleteFixture(t)
			expectVM2APIDeleteLocks(mock)
			expectVM2APIDeleteUnreferenced(mock)
			mock.ExpectQuery(`SELECT value FROM settings WHERE key=\$1 FOR SHARE`).WithArgs(service.SettingKeyAccountImportSettings).
				WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(test.raw))
			if test.blocked {
				mock.ExpectRollback()
			} else {
				mock.ExpectExec(`DELETE FROM vm2api_connections WHERE id=\$1`).WithArgs("conn").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			}
			err := repo.DeleteConnection(context.Background(), "conn")
			if test.blocked {
				require.ErrorIs(t, err, service.ErrVM2APIConnectionInUse)
			} else {
				require.NoError(t, err)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestVM2APIDeleteConnectionRejectsMalformedStoredDefaults(t *testing.T) {
	for _, raw := range []string{"", "null", "[]", "{", `{"enabled":"true"}`, `{"enabled":true} {}`, `{"unsupported":true}`} {
		repo, mock := vm2apiDeleteFixture(t)
		expectVM2APIDeleteLocks(mock)
		expectVM2APIDeleteUnreferenced(mock)
		mock.ExpectQuery(`SELECT value FROM settings WHERE key=\$1 FOR SHARE`).WithArgs(service.SettingKeyAccountImportSettings).
			WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(raw))
		mock.ExpectRollback()
		status, _ := infraerrors.ToHTTP(repo.DeleteConnection(context.Background(), "conn"))
		require.Equal(t, http.StatusInternalServerError, status, raw)
		require.NoError(t, mock.ExpectationsWereMet())
	}
}

func TestVM2APIDeleteConnectionHandlesMissingConnectionAndReadFailures(t *testing.T) {
	for _, failure := range []string{"begin", "table lock", "connection lock", "missing", "accounts", "bindings", "settings"} {
		t.Run(failure, func(t *testing.T) {
			repo, mock := vm2apiDeleteFixture(t)
			errDB := errors.New("storage unavailable")
			if failure == "begin" {
				mock.ExpectBegin().WillReturnError(errDB)
			} else {
				mock.ExpectBegin()
				lock := mock.ExpectExec(regexp.QuoteMeta(vm2apiDeleteReferenceLocksSQL))
				if failure == "table lock" {
					lock.WillReturnError(errDB)
				} else {
					lock.WillReturnResult(sqlmock.NewResult(0, 0))
					expectVM2APIDeleteReadFailure(mock, failure, errDB)
				}
				mock.ExpectRollback()
			}
			err := repo.DeleteConnection(context.Background(), "conn")
			if failure == "missing" {
				require.ErrorIs(t, err, service.ErrVM2APIConnectionNotFound)
			} else {
				require.ErrorIs(t, err, errDB)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func expectVM2APIDeleteReadFailure(mock sqlmock.Sqlmock, failure string, errDB error) {
	query := mock.ExpectQuery(`SELECT id FROM vm2api_connections WHERE id=\$1 FOR UPDATE`).WithArgs("conn")
	if failure == "missing" {
		query.WillReturnError(sql.ErrNoRows)
		return
	}
	if failure == "connection lock" {
		query.WillReturnError(errDB)
		return
	}
	query.WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("conn"))
	for _, item := range []struct{ name, query string }{
		{"accounts", vm2apiDeleteAccountReferenceSQL}, {"bindings", vm2apiDeleteBindingReferenceSQL},
	} {
		query := mock.ExpectQuery(regexp.QuoteMeta(item.query)).WithArgs("conn")
		if failure == item.name {
			query.WillReturnError(errDB)
			return
		}
		query.WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	}
	mock.ExpectQuery(`SELECT value FROM settings WHERE key=\$1 FOR SHARE`).WithArgs(service.SettingKeyAccountImportSettings).WillReturnError(errDB)
}

func TestVM2APIDeleteConnectionChecksDeletionResultAndForeignKeyRace(t *testing.T) {
	for _, failure := range []string{"none", "zero rows", "row count", "foreign key", "delete query", "commit", "commit foreign key"} {
		t.Run(failure, func(t *testing.T) {
			repo, mock := vm2apiDeleteFixture(t)
			expectVM2APIDeleteLocks(mock)
			expectVM2APIDeleteUnreferenced(mock)
			mock.ExpectQuery(`SELECT value FROM settings WHERE key=\$1 FOR SHARE`).WithArgs(service.SettingKeyAccountImportSettings).WillReturnError(sql.ErrNoRows)
			deletion := mock.ExpectExec(`DELETE FROM vm2api_connections WHERE id=\$1`).WithArgs("conn")
			errDB := errors.New("storage unavailable")
			expected := configureVM2APIDeleteResult(mock, deletion, failure, errDB)
			err := repo.DeleteConnection(context.Background(), "conn")
			if expected == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, expected)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func configureVM2APIDeleteResult(mock sqlmock.Sqlmock, deletion *sqlmock.ExpectedExec, failure string, errDB error) error {
	switch failure {
	case "zero rows":
		deletion.WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectRollback()
		return service.ErrVM2APIConnectionNotFound
	case "row count":
		deletion.WillReturnResult(sqlmock.NewErrorResult(errDB))
		mock.ExpectRollback()
		return errDB
	case "foreign key", "delete query":
		expected := errDB
		if failure == "foreign key" {
			errDB = &pq.Error{Code: "23503"}
			expected = service.ErrVM2APIConnectionInUse
		}
		deletion.WillReturnError(errDB)
		mock.ExpectRollback()
		return expected
	default:
		deletion.WillReturnResult(sqlmock.NewResult(0, 1))
		commit := mock.ExpectCommit()
		if failure == "commit foreign key" {
			commit.WillReturnError(&pq.Error{Code: "23503"})
			return service.ErrVM2APIConnectionInUse
		}
		if failure == "commit" {
			commit.WillReturnError(errDB)
			return errDB
		}
		return nil
	}
}
