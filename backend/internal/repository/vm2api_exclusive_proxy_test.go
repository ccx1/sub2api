//go:build unit

package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestVM2APIExclusiveWithoutProxyCodeKeepsIdentityValidation(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectBegin()
	tx, err := db.Begin()
	require.NoError(t, err)
	a := &admissionAccount{Account: &service.Account{ID: 41, Platform: "openai", Type: "oauth",
		Credentials: map[string]any{"chatgpt_account_id": "account", "chatgpt_user_id": "user"},
		Extra:       map[string]any{"execution_mode": "vm2api"}}}
	identity := service.ExclusiveUpstreamIdentity(a.Platform, a.Credentials, a.Type)
	mock.ExpectQuery(`SELECT s.enabled,s.admin_disabled,s.exclusive_mode,`).WithArgs(int64(41), int64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"enabled", "disabled", "selected", "identity", "source", "owner_active"}).
			AddRow(false, false, true, identity, "automatic", true))
	mock.ExpectExec(`UPDATE shared_pool_accounts SET upstream_identity=\$2`).
		WithArgs(int64(41), identity, "automatic").WillReturnResult(sqlmock.NewResult(0, 1))
	code := &service.ExclusiveCode{Platform: "openai", WithProxy: false}
	got, err := validateExclusiveActivationAccount(context.Background(), tx, a, code, 7)
	require.NoError(t, err)
	require.Equal(t, identity, got)
	require.False(t, code.WithProxy, "原始码规格不被 VM 覆盖")
	mock.ExpectRollback()
	require.NoError(t, tx.Rollback())
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestVM2APIExclusiveStateAllowsPlatformExitButNeverBorrowing(t *testing.T) {
	for _, vm := range []bool{false, true} {
		t.Run(fmt.Sprint(vm), func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			credentials := map[string]any{"chatgpt_account_id": "account", "chatgpt_user_id": "user"}
			identity := service.ExclusiveUpstreamIdentity("openai", credentials, "oauth")
			later, now := time.Now().Add(time.Hour), time.Now()
			columns := make([]string, 32)
			for i := range columns {
				columns[i] = fmt.Sprint(i)
			}
			mock.ExpectQuery(`(?s)SELECT a.id,s.owner_user_id,.*COALESCE\(a.extra->>'execution_mode','local'\)='vm2api' OR COALESCE\(g.with_proxy,FALSE\).*WHERE a.id=\$1`).
				WithArgs(int64(41)).WillReturnRows(sqlmock.NewRows(columns).AddRow(
				int64(41), int64(7), true, true, false, false, int64(3), int64(10), int64(1), identity, later, nil,
				"", false, "admitted", int64(1), int64(1), int64(4), now, true, identity, int64(1), now, true, true, true,
				"openai", []byte(`{"chatgpt_account_id":"account","chatgpt_user_id":"user"}`), "automatic", vm, "oauth", vm))
			state, err := readExclusiveAccountState(context.Background(), db, 41)
			require.NoError(t, err)
			require.True(t, state.Active)
			require.Equal(t, vm, state.Usable)
			require.False(t, state.BorrowReady)
			require.False(t, state.WithProxy, "保留原始独享码规格")
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestVM2APISharedProxyClearUsesTargetExecution(t *testing.T) {
	for _, mode := range []string{"local", "vm2api", "preserve"} {
		t.Run(mode, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			mock.ExpectBegin()
			tx, err := db.Begin()
			require.NoError(t, err)
			var patch map[string]any
			if mode == "preserve" {
				mock.ExpectQuery(`SELECT COALESCE\(extra->>'execution_mode','local'\)='vm2api' FROM accounts WHERE id=\$1`).
					WithArgs(int64(41)).WillReturnRows(sqlmock.NewRows([]string{"vm"}).AddRow(true))
			} else {
				patch = map[string]any{"execution_mode": mode}
			}
			vm, err := sharedVM2APIUpdateExecution(context.Background(), tx, 41, patch)
			require.NoError(t, err)
			require.Equal(t, mode != "local", vm)
			mock.ExpectRollback()
			require.NoError(t, tx.Rollback())
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestVM2APISharedExclusiveSwitchClearsProxyAtomically(t *testing.T) {
	for _, mode := range []string{"local", "vm2api", "preserve"} {
		t.Run(mode, func(t *testing.T) {
			r, mock := newSharedDailyCooldownRepository(t)
			expectSharedDailyCooldownLock(mock).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(41))
			columns := make([]string, 32)
			for i := range columns {
				columns[i] = fmt.Sprint(i)
			}
			identity := service.ExclusiveUpstreamIdentity("openai", map[string]any{"chatgpt_account_id": "a", "chatgpt_user_id": "u"}, "oauth")
			mock.ExpectQuery(`(?s)SELECT a.id,s.owner_user_id,.*WHERE a.id=\$1`).WithArgs(int64(41)).
				WillReturnRows(sqlmock.NewRows(columns).AddRow(int64(41), int64(7), true, true, false, false,
					int64(3), int64(10), int64(1), identity, time.Now().Add(time.Hour), nil, "", false, "unconfigured",
					int64(0), int64(0), int64(0), nil, false, identity, int64(0), nil, false, true, true,
					"openai", []byte(`{"chatgpt_account_id":"a","chatgpt_user_id":"u"}`), "automatic", true, "oauth", mode == "preserve"))
			in := service.SharedPoolAccountUpdate{Name: "hosted", Concurrency: 2, ProxyChanged: true,
				ExecutionExtra: map[string]any{"execution_mode": mode, "proxy_mode": "direct"}}
			patchJSON := `{"execution_mode":"vm2api","proxy_mode":"direct"}`
			if mode == "preserve" {
				in.ExecutionExtra = nil
				patchJSON = `{"proxy_mode":"direct"}`
				mock.ExpectQuery(`SELECT COALESCE\(extra->>'execution_mode','local'\)='vm2api' FROM accounts WHERE id=\$1`).
					WithArgs(int64(41)).WillReturnRows(sqlmock.NewRows([]string{"vm"}).AddRow(true))
			}
			if mode == "local" {
				mock.ExpectRollback()
				require.ErrorContains(t, r.UpdateSharedAccount(t.Context(), 7, 41, in), "请保留自有代理")
				return
			}
			mock.ExpectExec(`(?s)UPDATE accounts SET name=\$2,concurrency=\$3,.*WHERE id=\$1`).
				WithArgs(int64(41), "hosted", 2, nil, true, nil).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`UPDATE accounts SET extra=COALESCE\(extra,'\{\}'::jsonb\)\|\|\$2::jsonb,updated_at=NOW\(\) WHERE id=\$1`).
				WithArgs(int64(41), patchJSON).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`(?s)UPDATE accounts SET extra=jsonb_set.*WHERE id=\$1`).WithArgs(int64(41), 2).WillReturnResult(sqlmock.NewResult(0, 1))
			expectSharedDailyCooldownOutbox(mock).WillReturnResult(sqlmock.NewResult(1, 1))
			mock.ExpectCommit()
			require.NoError(t, r.UpdateSharedAccount(t.Context(), 7, 41, in))
		})
	}
}
