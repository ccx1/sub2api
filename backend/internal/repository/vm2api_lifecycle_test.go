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

func TestVM2APICompleteReadyRejectsDisabledConnectionBeforeCredentialRemoval(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectBegin()
	expectVM2APIFeatureRead(mock, true)
	mock.ExpectQuery(`SELECT .* FROM accounts WHERE id=\$1 FOR UPDATE`).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiAccountColumns, ",")).AddRow(int64(7), "account", "openai", "oauth", []byte(`{"access_token":"secret"}`), []byte(`{"execution_mode":"vm2api","vm2api_connection_id":"conn"}`), "active", true, 2, nil, nil, false))
	mock.ExpectQuery(`SELECT .* FROM vm2api_connections WHERE id=\$1 FOR SHARE`).WithArgs("conn").WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiConnectionColumns, ",")).AddRow("conn", "connection", "http://vm.test", "cipher", "tenant", "docker", "", false, "vm2api"))
	mock.ExpectRollback()
	err = NewVM2APIRepository(db).CompleteReady(context.Background(), service.VM2APILease{AccountID: 7, Generation: 3, WorkerID: "worker"}, &service.VM2APIAccountBinding{ConnectionID: "conn"})
	require.ErrorIs(t, err, service.ErrVM2APIChanged)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestVM2APIReconcileUsesConnectionStateForRemoteDesiredState(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "disable", true: "enable"}[enabled], func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			oldDesired, nextDesired := "ready", "stopped"
			if enabled {
				oldDesired, nextDesired = "stopped", "ready"
			}
			mock.ExpectBegin()
			expectVM2APIFeatureRead(mock, true)
			mock.ExpectQuery(`SELECT .* FROM accounts WHERE id=\$1 FOR UPDATE`).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiAccountColumns, ",")).AddRow(int64(7), "account", "openai", "oauth", []byte(`{}`), []byte(`{"execution_mode":"vm2api","vm2api_connection_id":"conn"}`), "active", true, 2, nil, nil, false))
			mock.ExpectQuery(`SELECT .* FROM vm2api_connections WHERE id=\$1 FOR SHARE`).WithArgs("conn").WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiConnectionColumns, ",")).AddRow("conn", "connection", "http://vm.test", "cipher", "tenant", "docker", "", enabled, "vm2api"))
			mock.ExpectQuery(`SELECT .* FROM vm2api_account_bindings WHERE account_id=\$1 FOR UPDATE`).WithArgs(int64(7)).WillReturnRows(vm2apiBindingRows().AddRow(int64(7), "conn", "vm-7", "key", "cipher", "", "digest", "digest", "identity", oldDesired, "pending", int64(3), "", nil, 1, []byte(`{}`)))
			mock.ExpectExec(`UPDATE vm2api_account_bindings SET desired_state=\$2,observed_state='pending',generation=generation\+1,next_attempt_at=NOW\(\),updated_at=NOW\(\) WHERE account_id=\$1`).WithArgs(int64(7), nextDesired).WillReturnResult(sqlmock.NewResult(0, 1))
			// 绑定打回 pending 时同事务降级调度镜像并通知调度器。
			mock.ExpectExec(`(?s)UPDATE accounts SET extra=COALESCE\(extra,'\{\}'::jsonb\)\|\|jsonb_build_object\('vm2api_state',\$2::text\)`).WithArgs(int64(7), "pending").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`INSERT INTO scheduler_outbox`).WithArgs(service.SchedulerOutboxEventAccountChanged, int64(7), nil, nil, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			require.NoError(t, NewVM2APIRepository(db).ReconcileAccount(context.Background(), 7))
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestVM2APIReconcileStopsExpiredAccount(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	expired := time.Now().Add(-time.Hour)
	mock.ExpectBegin()
	expectVM2APIFeatureRead(mock, true)
	mock.ExpectQuery(`SELECT .* FROM accounts WHERE id=\$1 FOR UPDATE`).WithArgs(int64(7)).WillReturnRows(
		sqlmock.NewRows(strings.Split(vm2apiAccountColumns, ",")).AddRow(
			int64(7), "account", "openai", "oauth", []byte(`{}`),
			[]byte(`{"execution_mode":"vm2api","vm2api_connection_id":"conn"}`),
			"active", true, 2, nil, expired, true,
		),
	)
	mock.ExpectQuery(`SELECT .* FROM vm2api_connections WHERE id=\$1 FOR SHARE`).WithArgs("conn").WillReturnRows(
		sqlmock.NewRows(strings.Split(vm2apiConnectionColumns, ",")).AddRow("conn", "connection", "http://vm.test", "cipher", "tenant", "docker", "", true, "vm2api"),
	)
	mock.ExpectQuery(`SELECT .* FROM vm2api_account_bindings WHERE account_id=\$1 FOR UPDATE`).WithArgs(int64(7)).WillReturnRows(
		vm2apiBindingRows().AddRow(int64(7), "conn", "vm-7", "key", "cipher", "", "digest", "digest", "identity", "ready", "ready", int64(3), "", nil, 1, []byte(`{}`)),
	)
	mock.ExpectExec(`UPDATE vm2api_account_bindings SET desired_state=\$2,observed_state='pending',generation=generation\+1,next_attempt_at=NOW\(\),updated_at=NOW\(\) WHERE account_id=\$1`).WithArgs(int64(7), "stopped").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`(?s)UPDATE accounts SET extra=COALESCE\(extra,'\{\}'::jsonb\)\|\|jsonb_build_object\('vm2api_state',\$2::text\)`).WithArgs(int64(7), "pending").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO scheduler_outbox`).WithArgs(service.SchedulerOutboxEventAccountChanged, int64(7), nil, nil, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	require.NoError(t, NewVM2APIRepository(db).ReconcileAccount(context.Background(), 7))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestVM2APIManualReconcileKeepsSettledBindingSchedulable(t *testing.T) {
	for _, test := range []struct{ desired, observed, extra string }{
		{"ready", "ready", `{"execution_mode":"vm2api","vm2api_connection_id":"conn","vm2api_state":"ready"}`},
		{"deleted", "stopped", `{"execution_mode":"local","vm2api_connection_id":"","vm2api_state":"stopped"}`},
	} {
		t.Run(test.observed, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			mock.ExpectBegin()
			expectVM2APIFeatureRead(mock, true)
			mock.ExpectQuery(`SELECT .* FROM accounts WHERE id=\$1 FOR UPDATE`).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiAccountColumns, ",")).AddRow(int64(7), "account", "openai", "oauth", []byte(`{}`), []byte(test.extra), "active", true, 2, nil, nil, false))
			if test.desired == "ready" {
				mock.ExpectQuery(`SELECT .* FROM vm2api_connections WHERE id=\$1 FOR SHARE`).WithArgs("conn").WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiConnectionColumns, ",")).AddRow("conn", "connection", "http://vm.test", "cipher", "tenant", "docker", "", true, "vm2api"))
			}
			mock.ExpectQuery(`SELECT .* FROM vm2api_account_bindings WHERE account_id=\$1 FOR UPDATE`).WithArgs(int64(7)).WillReturnRows(vm2apiBindingRows().AddRow(int64(7), "conn", "vm-7", "key", "cipher", "", "digest", "digest", "identity", test.desired, test.observed, int64(3), "", nil, 4, []byte(`{}`)))
			// 手动重新同步只提前下一次检查，不打回 pending、不降级调度镜像。
			mock.ExpectExec(`UPDATE vm2api_account_bindings SET next_attempt_at=NOW\(\),updated_at=NOW\(\) WHERE account_id=\$1`).WithArgs(int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			require.NoError(t, NewVM2APIRepository(db).ReconcileAccount(context.Background(), 7))
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
