package repository

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func expectVM2APIFeatureRead(mock sqlmock.Sqlmock, enabled bool) {
	mock.ExpectExec(regexp.QuoteMeta(vm2apiFeatureSharedLockSQL)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta(vm2apiFeatureReadSQL)).WithArgs(service.VM2APIEnabledSettingKey).
		WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(strconv.FormatBool(enabled)))
}

func TestVM2APIFeatureReadDefaultsAndFailsClosed(t *testing.T) {
	for _, value := range []string{"true", "false", "invalid"} {
		t.Run(value, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			mock.ExpectQuery(regexp.QuoteMeta(vm2apiFeatureReadSQL)).WithArgs(service.VM2APIEnabledSettingKey).
				WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(value))
			enabled, err := (&vm2apiRepository{db: db}).VM2APIEnabled(context.Background())
			require.Equal(t, value == "true", enabled)
			require.Equal(t, value == "invalid", err != nil)
			require.Contains(t, vm2apiFeatureReadSQL, "'true'")
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestVM2APIFeatureTogglePersistsAndQueuesWithoutChangingManualControls(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(strconv.FormatBool(enabled), func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			mock.ExpectBegin()
			mock.ExpectExec(regexp.QuoteMeta(vm2apiFeatureWriteLockSQL)).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery(regexp.QuoteMeta(vm2apiFeatureReadSQL)).WithArgs(service.VM2APIEnabledSettingKey).
				WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(strconv.FormatBool(!enabled)))
			mock.ExpectExec(`(?s)INSERT INTO settings.*ON CONFLICT`).WithArgs(service.VM2APIEnabledSettingKey, strconv.FormatBool(enabled)).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery(`(?s)UPDATE accounts SET extra=.*vm2api_state','pending'.*WHERE extra->>'execution_mode'='vm2api'.*RETURNING id`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(7)))
			mock.ExpectExec(`(?s)UPDATE vm2api_account_bindings SET.*WHEN desired_state='deleted' THEN 'deleted'.*generation=generation\+1.*WHERE observed_state<>'deleted'`).WithArgs(enabled).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`INSERT INTO scheduler_outbox`).WithArgs(service.SchedulerOutboxEventAccountChanged, int64(7), nil, nil, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			require.NoError(t, (&vm2apiRepository{db: db}).SetVM2APIEnabled(context.Background(), enabled))
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestVM2APIFeatureToggleRollsBackWhenSchedulingInvalidationFails(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(vm2apiFeatureWriteLockSQL)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta(vm2apiFeatureReadSQL)).WithArgs(service.VM2APIEnabledSettingKey).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow("true"))
	mock.ExpectExec(`(?s)INSERT INTO settings.*ON CONFLICT`).WithArgs(service.VM2APIEnabledSettingKey, "false").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?s)UPDATE accounts SET extra=`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(7)))
	mock.ExpectExec(`(?s)UPDATE vm2api_account_bindings SET`).WithArgs(false).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO scheduler_outbox`).WithArgs(service.SchedulerOutboxEventAccountChanged, int64(7), nil, nil, sqlmock.AnyArg()).WillReturnError(errors.New("outbox insert failed"))
	mock.ExpectRollback()
	require.Error(t, (&vm2apiRepository{db: db}).SetVM2APIEnabled(context.Background(), false))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestVM2APIFeatureRepeatedSaveDoesNotResetReadyBindings(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(vm2apiFeatureWriteLockSQL)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta(vm2apiFeatureReadSQL)).WithArgs(service.VM2APIEnabledSettingKey).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow("true"))
	mock.ExpectExec(`(?s)INSERT INTO settings.*ON CONFLICT`).WithArgs(service.VM2APIEnabledSettingKey, "true").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, (&vm2apiRepository{db: db}).SetVM2APIEnabled(context.Background(), true))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestVM2APIFeatureCompleteReadyRejectsClosedSwitch(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectBegin()
	expectVM2APIFeatureRead(mock, false)
	mock.ExpectRollback()
	err = NewVM2APIRepository(db).CompleteReady(context.Background(), service.VM2APILease{}, &service.VM2APIAccountBinding{})
	require.ErrorIs(t, err, service.ErrVM2APIChanged)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestVM2APIFeatureMutationBlocksReadyButKeepsCleanupAvailable(t *testing.T) {
	for _, ready := range []bool{true, false} {
		t.Run(strconv.FormatBool(ready), func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			mock.ExpectBegin()
			mock.ExpectExec(regexp.QuoteMeta(vm2apiFeatureSharedLockSQL)).WillReturnResult(sqlmock.NewResult(0, 1))
			if ready {
				mock.ExpectQuery(regexp.QuoteMeta(vm2apiFeatureReadSQL)).WithArgs(service.VM2APIEnabledSettingKey).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow("false"))
				mock.ExpectRollback()
			} else {
				mock.ExpectCommit()
			}
			called := false
			err = (&vm2apiRepository{db: db}).WithVM2APIFeatureMutation(context.Background(), ready, func(context.Context) error { called = true; return nil })
			require.Equal(t, !ready, called)
			if ready {
				require.ErrorIs(t, err, service.ErrVM2APIChanged)
			} else {
				require.NoError(t, err)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestVM2APIFeatureDiscoveryCannotReenableWhileClosed(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectBegin()
	expectVM2APIFeatureRead(mock, false)
	mock.ExpectQuery(`SELECT .* FROM accounts WHERE id=\$1 FOR UPDATE`).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiAccountColumns, ",")).AddRow(int64(7), "account", "openai", "oauth", []byte(`{}`), []byte(`{"execution_mode":"vm2api","vm2api_connection_id":"conn"}`), "active", true, 2, nil, nil, false))
	mock.ExpectQuery(`SELECT .* FROM vm2api_connections WHERE id=\$1 FOR SHARE`).WithArgs("conn").WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiConnectionColumns, ",")).AddRow("conn", "connection", "http://vm.test", "cipher", "tenant", "docker", "", true, "vm2api"))
	mock.ExpectQuery(`SELECT .* FROM vm2api_account_bindings WHERE account_id=\$1 FOR UPDATE`).WithArgs(int64(7)).WillReturnRows(vm2apiBindingRows().AddRow(int64(7), "conn", "vm-7", "key", "cipher", "", "digest", "digest", "identity", "stopped", "stopped", int64(3), "", nil, 1, []byte(`{}`)))
	mock.ExpectCommit()
	require.NoError(t, (&vm2apiRepository{db: db}).refreshAccount(context.Background(), 7, false))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestVM2APIFeatureMutationUsesGuardTransactionWithSingleConnection(t *testing.T) {
	for _, ready := range []bool{true, false} {
		t.Run(strconv.FormatBool(ready), func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			db.SetMaxOpenConns(1)
			db.SetMaxIdleConns(1)
			mock.ExpectBegin()
			mock.ExpectExec(regexp.QuoteMeta(vm2apiFeatureSharedLockSQL)).WillReturnResult(sqlmock.NewResult(0, 1))
			if ready {
				mock.ExpectQuery(regexp.QuoteMeta(vm2apiFeatureReadSQL)).WithArgs(service.VM2APIEnabledSettingKey).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow("true"))
			}
			mock.ExpectQuery(`SELECT .* FROM vm2api_account_bindings WHERE account_id=\$1`).WithArgs(int64(7)).WillReturnRows(vm2apiBindingRows())
			mock.ExpectQuery(`SELECT .* FROM accounts WHERE id=\$1`).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiAccountColumns, ",")))
			mock.ExpectQuery(`SELECT .* FROM vm2api_connections WHERE id=\$1`).WithArgs("conn").WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiConnectionColumns, ",")))
			mock.ExpectQuery(regexp.QuoteMeta(vm2apiFeatureReadSQL)).WithArgs(service.VM2APIEnabledSettingKey).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(strconv.FormatBool(ready)))
			mock.ExpectQuery(`SELECT .* FROM vm2api_account_bindings ORDER BY account_id`).WillReturnRows(vm2apiBindingRows())
			mock.ExpectQuery(`SELECT .* FROM vm2api_connections ORDER BY created_at,id`).WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiConnectionColumns, ",")))
			mock.ExpectCommit()
			repo := &vm2apiRepository{db: db}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			err = repo.WithVM2APIFeatureMutation(ctx, ready, func(guarded context.Context) error {
				_, err := repo.GetBinding(guarded, 7)
				require.NoError(t, err)
				_, err = repo.CurrentAccount(guarded, 7)
				require.NoError(t, err)
				_, err = repo.GetConnection(guarded, "conn")
				require.NoError(t, err)
				enabled, err := repo.VM2APIEnabled(guarded)
				require.NoError(t, err)
				require.Equal(t, ready, enabled)
				_, err = repo.ListAccountBindings(guarded)
				require.NoError(t, err)
				_, err = repo.ListConnections(guarded)
				return err
			})
			require.NoError(t, err)
			require.Zero(t, db.Stats().WaitCount, "校验查询不能二次借用已被guard占用的连接")
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
