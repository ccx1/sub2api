package main

import (
	"bytes"
	"database/sql"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestCLIPreviewOutputContainsOnlySafeAccountReferences(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	require.NoError(t, err)
	a := identityFixture(17, "private-upstream-id")
	mock.ExpectQuery(scanSQL).WillReturnRows(scanRows([]accountRecord{a}))
	mock.ExpectClose()
	var output bytes.Buffer
	err = run(t.Context(), nil, func(name string) string {
		require.Equal(t, "EXCLUSIVE_IDENTITY_DATABASE_URL", name)
		return "postgres://fixture:private-password@localhost/fixture"
	}, func(driver, dsn string) (*sql.DB, error) {
		require.Equal(t, "postgres", driver)
		return db, nil
	}, &output)
	require.NoError(t, err)
	require.Contains(t, output.String(), `"mode": "preview"`)
	require.Contains(t, output.String(), `"account_id": 17`)
	for _, sensitive := range []string{"private-upstream-id", "private-password", "fixture-token", a.parsed, "credentials"} {
		require.NotContains(t, output.String(), sensitive)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestCLIRejectsInlineDSNAndRedactsConnectionErrors(t *testing.T) {
	open := func(string, string) (*sql.DB, error) { return nil, errors.New("private DSN and password") }
	getenv := func(string) string { return "private DSN and password" }
	var output bytes.Buffer
	for _, args := range [][]string{{"-dsn", "private DSN"}, {"postgres://private"}, {"-timeout", "0s"}} {
		err := run(t.Context(), args, getenv, open, &output)
		require.Error(t, err)
		require.NotContains(t, err.Error(), "private")
	}
	require.EqualError(t, run(t.Context(), nil, getenv, open, &output), "database connection configuration failed")
	require.NoError(t, run(t.Context(), []string{"-help"}, getenv, open, &output))
	require.Contains(t, output.String(), "read-only preview")
}
