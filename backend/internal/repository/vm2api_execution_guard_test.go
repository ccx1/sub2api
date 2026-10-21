package repository

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestVM2APIExecutionBlockedWaitsForLeftoverVMStop(t *testing.T) {
	for _, blocked := range []bool{true, false} {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		// 已切回本地但残留 VM 未确认停止时，本地执行同样被挡住。
		mock.ExpectQuery(`(?s)SELECT COALESCE\(a.extra->>'execution_mode','local'\)='vm2api'.*COALESCE\(b.observed_state NOT IN \('stopped','deleted'\),FALSE\).*LEFT JOIN vm2api_account_bindings b ON b.account_id=a.id.*a.deleted_at IS NULL`).
			WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"blocked"}).AddRow(blocked))
		got, err := (&accountRepository{sql: db}).VM2APIExecutionBlocked(context.Background(), 7)
		require.NoError(t, err)
		require.Equal(t, blocked, got)
		require.NoError(t, mock.ExpectationsWereMet())
		db.Close()
	}
}

func TestVM2APIExecutionBlockedFailsClosedForMissingAccount(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectQuery(`SELECT COALESCE`).WithArgs(int64(9)).WillReturnRows(sqlmock.NewRows([]string{"blocked"}))
	got, err := (&accountRepository{sql: db}).VM2APIExecutionBlocked(context.Background(), 9)
	require.NoError(t, err)
	require.True(t, got)
	require.NoError(t, mock.ExpectationsWereMet())
}
