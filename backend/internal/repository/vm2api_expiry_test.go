package repository

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestVM2APICurrentAccountReadsExpiryPolicy(t *testing.T) {
	for _, expires := range []*time.Time{nil, new(time.Now().Add(-time.Hour))} {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })
		mock.ExpectQuery(`SELECT .*expires_at,auto_pause_on_expired FROM accounts WHERE id=\$1`).WithArgs(int64(7)).WillReturnRows(
			sqlmock.NewRows(strings.Split(vm2apiAccountColumns, ",")).AddRow(
				int64(7), "account", "openai", "oauth", []byte(`{}`),
				[]byte(`{"execution_mode":"vm2api","vm2api_connection_id":"conn"}`),
				"active", true, 2, nil, expires, true,
			),
		)
		state, err := NewVM2APIRepository(db).CurrentAccount(context.Background(), 7)
		require.NoError(t, err)
		require.Equal(t, expires, state.Account.ExpiresAt)
		require.True(t, state.Account.AutoPauseOnExpired)
		require.NoError(t, mock.ExpectationsWereMet())
	}
}

func TestVM2APICompleteReadyRejectsExpiredAccount(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectBegin()
	expectVM2APIFeatureRead(mock, true)
	mock.ExpectQuery(`SELECT .* FROM accounts WHERE id=\$1 FOR UPDATE`).WithArgs(int64(7)).WillReturnRows(
		sqlmock.NewRows(strings.Split(vm2apiAccountColumns, ",")).AddRow(
			int64(7), "account", "openai", "oauth", []byte(`{"access_token":"secret"}`),
			[]byte(`{"execution_mode":"vm2api","vm2api_connection_id":"conn"}`),
			"active", true, 2, nil, time.Now().Add(-time.Hour), true,
		),
	)
	mock.ExpectRollback()
	err = NewVM2APIRepository(db).CompleteReady(context.Background(), service.VM2APILease{AccountID: 7}, &service.VM2APIAccountBinding{ConnectionID: "conn"})
	require.ErrorIs(t, err, service.ErrVM2APIChanged)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestVM2APIExpiryDoesNotPermanentlyDisableManualScheduling(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	now := time.Now()
	mock.ExpectQuery(`(?s)UPDATE accounts SET schedulable = FALSE.*expires_at <= \$1.*COALESCE\(LOWER\(BTRIM\(extra->>'execution_mode'\)\), 'local'\) <> 'vm2api'.*RETURNING id`).
		WithArgs(now).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	count, err := (&accountRepository{sql: db}).AutoPauseExpiredAccounts(context.Background(), now)
	require.NoError(t, err)
	require.Zero(t, count)
	require.NoError(t, mock.ExpectationsWereMet())
}
