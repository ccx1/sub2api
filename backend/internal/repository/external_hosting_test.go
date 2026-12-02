package repository

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestExternalHostingRepositoryReadsProviderAndBindingResources(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	repo := NewVM2APIRepository(db)
	mock.ExpectQuery(`SELECT .* FROM vm2api_connections WHERE id=\$1`).WithArgs("cps").
		WillReturnRows(sqlmock.NewRows(strings.Split(vm2apiConnectionColumns, ",")).AddRow("cps", "CPS", "https://cps.invalid", "encrypted", "", "docker", "", true, "cps"))
	connection, err := repo.GetConnection(context.Background(), "cps")
	require.NoError(t, err)
	require.Equal(t, "cps", connection.HostingProvider())
	mock.ExpectQuery(`SELECT .* FROM vm2api_account_bindings WHERE account_id=\$1`).WithArgs(int64(7)).
		WillReturnRows(vm2apiBindingRows().AddRow(int64(7), "cps", "stable-binding", "key", "encrypted", "", "digest", "digest", "identity", "ready", "ready", int64(3), "", nil, 1,
			[]byte(`{"remote_account_id":"remote","remote_group_id":"group"}`)))
	binding, err := repo.GetBinding(context.Background(), 7)
	require.NoError(t, err)
	require.Equal(t, "remote", binding.ProviderState["remote_account_id"])
	mock.ExpectExec(regexp.QuoteMeta(vm2apiSaveBindingSQL)).WithArgs(int64(7), int64(3), "worker", "key", "encrypted", "", "digest", "digest", "identity", "ready",
		`{"remote_account_id":"remote","remote_group_id":"group"}`).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, repo.SaveBinding(context.Background(), service.VM2APILease{AccountID: 7, Generation: 3, WorkerID: "worker"}, binding))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestExternalHostingRepositoryRejectsConcurrentProviderReplacement(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectExec(`(?s)INSERT INTO vm2api_connections.*WHERE vm2api_connections.provider=EXCLUDED.provider`).
		WithArgs("conn", "CPS", "https://cps.invalid", "encrypted", "", "docker", "", true, "cps").
		WillReturnResult(sqlmock.NewResult(0, 0))
	connection := &service.VM2APIConnection{ID: "conn", Provider: "cps", Name: "CPS", BaseURL: "https://cps.invalid",
		ManagementKeyCiphertext: "encrypted", RuntimeType: "docker", Enabled: true}
	require.Error(t, NewVM2APIRepository(db).SaveConnection(context.Background(), connection))
	require.NoError(t, mock.ExpectationsWereMet())
}
