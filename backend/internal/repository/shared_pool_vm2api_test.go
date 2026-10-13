//go:build unit

package repository

import (
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestVM2APISharedUpdatePersistsExecutionAfterProxyAndRollsBack(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "rollback"}[fail], func(t *testing.T) {
			r, mock := newSharedDailyCooldownRepository(t)
			in := service.SharedPoolAccountUpdate{Name: "hosted", Concurrency: 2, ProxyChanged: true,
				ExecutionExtra: map[string]any{"execution_mode": "vm2api", "vm2api_connection_id": "conn", "proxy_mode": "direct"}}
			expectSharedDailyCooldownLock(mock).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(41))
			mock.ExpectQuery(`(?s)SELECT a.id,s.owner_user_id,.*FROM accounts a JOIN shared_pool_accounts.*WHERE a.id=\$1`).
				WithArgs(int64(41)).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			mock.ExpectExec(`(?s)UPDATE accounts SET name=\$2,concurrency=\$3,.*WHERE id=\$1`).
				WithArgs(int64(41), "hosted", 2, nil, true, nil).WillReturnResult(sqlmock.NewResult(0, 1))
			patch := mock.ExpectExec(`UPDATE accounts SET extra=COALESCE\(extra,'\{\}'::jsonb\)\|\|\$2::jsonb,updated_at=NOW\(\) WHERE id=\$1`).
				WithArgs(int64(41), `{"execution_mode":"vm2api","proxy_mode":"direct","vm2api_connection_id":"conn"}`)
			if fail {
				patch.WillReturnError(errors.New("patch failed"))
				mock.ExpectRollback()
				require.Error(t, r.UpdateSharedAccount(t.Context(), 7, 41, in))
				return
			}
			patch.WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`(?s)UPDATE accounts SET extra=jsonb_set.*WHERE id=\$1`).WithArgs(int64(41), 2).WillReturnResult(sqlmock.NewResult(0, 1))
			expectSharedDailyCooldownOutbox(mock).WillReturnResult(sqlmock.NewResult(1, 1))
			mock.ExpectCommit()
			require.NoError(t, r.UpdateSharedAccount(t.Context(), 7, 41, in))
		})
	}
}
