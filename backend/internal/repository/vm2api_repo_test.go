package repository

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func vm2apiBindingRows() *sqlmock.Rows {
	return sqlmock.NewRows(strings.Split(vm2apiBindingColumns, ","))
}

func TestVM2APIClaimWorkUsesAtomicSkipLockedLease(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectQuery(`(?s)UPDATE vm2api_account_bindings SET lease_owner=.*FOR UPDATE SKIP LOCKED.*RETURNING`).
		WithArgs("worker", float64(120)).WillReturnRows(vm2apiBindingRows().AddRow(int64(7), "conn", "vm-7", "", "", "", "", "", "", "ready", "pending", int64(3), "", nil, 1))
	work, err := NewVM2APIRepository(db).ClaimWork(context.Background(), "worker", 2*time.Minute)
	require.NoError(t, err)
	require.Equal(t, int64(7), work.Lease.AccountID)
	require.Equal(t, int64(3), work.Lease.Generation)
	require.Equal(t, "worker", work.Lease.WorkerID)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestVM2APISaveBindingRejectsStaleGeneration(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	b := &service.VM2APIAccountBinding{AccountID: 7, ObservedState: "ready"}
	mock.ExpectExec(regexp.QuoteMeta(vm2apiSaveBindingSQL)).WithArgs(int64(7), int64(3), "worker", "", "", "", "", "", "", "ready").WillReturnResult(sqlmock.NewResult(0, 0))
	err = NewVM2APIRepository(db).SaveBinding(context.Background(), service.VM2APILease{AccountID: 7, Generation: 3, WorkerID: "worker"}, b)
	require.ErrorIs(t, err, service.ErrVM2APIChanged)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestVM2APICompleteReadyStopsWhenAccountWasDisabled(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM accounts WHERE id=\$1 FOR UPDATE`).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiAccountColumns, ",")).AddRow(int64(7), "account", "openai", "oauth", []byte(`{"access_token":"secret"}`), []byte(`{"execution_mode":"vm2api","vm2api_connection_id":"conn"}`), "disabled", true, 2, nil))
	mock.ExpectRollback()
	err = NewVM2APIRepository(db).CompleteReady(context.Background(), service.VM2APILease{AccountID: 7, Generation: 3, WorkerID: "worker"}, &service.VM2APIAccountBinding{ConnectionID: "conn"})
	require.ErrorIs(t, err, service.ErrVM2APIChanged)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestVM2APICompleteReadyClearsCredentialsAndEnqueuesSnapshotAtomically(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM accounts WHERE id=\$1 FOR UPDATE`).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiAccountColumns, ",")).AddRow(int64(7), "account", "openai", "oauth", []byte(`{"access_token":"secret","chatgpt_account_id":"stable"}`), []byte(`{"execution_mode":"vm2api","vm2api_connection_id":"conn"}`), "active", true, 2, nil))
	mock.ExpectQuery(`SELECT .* FROM vm2api_connections WHERE id=\$1 FOR SHARE`).WithArgs("conn").WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiConnectionColumns, ",")).AddRow("conn", "connection", "http://vm.test", "cipher", "tenant", "docker", "", true))
	mock.ExpectExec(regexp.QuoteMeta(vm2apiSaveBindingSQL)).WithArgs(int64(7), int64(3), "worker", "key", "cipher", "", "digest", "digest", "identity", "ready").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`SET LOCAL sub2api.vm2api_worker_update='true'`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`(?s)UPDATE accounts SET credentials=\(credentials.*- 'access_token'.*- 'refresh_token'.*vm2api_identity_digest`).WithArgs(int64(7), "vm-7", "identity", `{"chatgpt_account_id":"stable"}`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO scheduler_outbox`).WithArgs(service.SchedulerOutboxEventAccountChanged, int64(7), nil, nil, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	b := &service.VM2APIAccountBinding{ConnectionID: "conn", VMID: "vm-7", KeyID: "key", KeyCiphertext: "cipher", CredentialDigest: "digest", ImportedDigest: "digest", IdentityDigest: "identity", ObservedState: "ready"}
	err = NewVM2APIRepository(db).CompleteReady(context.Background(), service.VM2APILease{AccountID: 7, Generation: 3, WorkerID: "worker"}, b)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}
