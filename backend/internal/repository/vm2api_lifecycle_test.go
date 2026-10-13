package repository

import (
	"context"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestVM2APICompleteReadyRejectsDisabledConnectionBeforeCredentialRemoval(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM accounts WHERE id=\$1 FOR UPDATE`).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiAccountColumns, ",")).AddRow(int64(7), "account", "openai", "oauth", []byte(`{"access_token":"secret"}`), []byte(`{"execution_mode":"vm2api","vm2api_connection_id":"conn"}`), "active", true, 2, nil))
	mock.ExpectQuery(`SELECT .* FROM vm2api_connections WHERE id=\$1 FOR SHARE`).WithArgs("conn").WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiConnectionColumns, ",")).AddRow("conn", "connection", "http://vm.test", "cipher", "tenant", "docker", "", false))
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
			mock.ExpectQuery(`SELECT .* FROM accounts WHERE id=\$1 FOR UPDATE`).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiAccountColumns, ",")).AddRow(int64(7), "account", "openai", "oauth", []byte(`{}`), []byte(`{"execution_mode":"vm2api","vm2api_connection_id":"conn"}`), "active", true, 2, nil))
			mock.ExpectQuery(`SELECT .* FROM vm2api_connections WHERE id=\$1 FOR SHARE`).WithArgs("conn").WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiConnectionColumns, ",")).AddRow("conn", "connection", "http://vm.test", "cipher", "tenant", "docker", "", enabled))
			mock.ExpectQuery(`SELECT .* FROM vm2api_account_bindings WHERE account_id=\$1 FOR UPDATE`).WithArgs(int64(7)).WillReturnRows(vm2apiBindingRows().AddRow(int64(7), "conn", "vm-7", "key", "cipher", "", "digest", "digest", "identity", oldDesired, "pending", int64(3), "", nil, 1))
			mock.ExpectExec(`UPDATE vm2api_account_bindings SET desired_state=\$2,observed_state='pending',generation=generation\+1,next_attempt_at=NOW\(\),updated_at=NOW\(\) WHERE account_id=\$1`).WithArgs(int64(7), nextDesired).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			require.NoError(t, NewVM2APIRepository(db).ReconcileAccount(context.Background(), 7))
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
