package repository

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

var tokenGuardLoginTestColumns = []string{
	"id", "name", "platform", "type", "credentials", "extra", "proxy_id", "status",
	"error_message", "schedulable", "updated_at", "expires_at", "auto_pause_on_expired",
	"parent_account_id", "proxy_fallback_origin_id",
}

func tokenGuardLoginTestRow(status string, version time.Time) *sqlmock.Rows {
	return sqlmock.NewRows(tokenGuardLoginTestColumns).AddRow(int64(7), "User@example.com", "openai", "oauth",
		`{"access_token":"old","email":"User@example.com"}`, `{"proxy_mode":"random","nested":{"v":1}}`,
		int64(11), status, "keep error", false, version, version.Add(-time.Hour), true, nil, int64(12))
}

func TestAccountTokenGuardLoginFindNormalizesEmailAndKeepsDisabled(t *testing.T) {
	for _, predicate := range []string{"a.deleted_at IS NULL", "a.platform='openai'", "a.type='oauth'", "a.parent_account_id IS NULL", "LOWER(TRIM(a.name))=$1", "LOWER(TRIM(a.credentials->>'email'))=$1"} {
		require.Contains(t, tokenGuardLoginAccountsSQL, predicate)
	}
	require.NotContains(t, tokenGuardLoginAccountsSQL, "a.status IN")
	require.NotContains(t, tokenGuardLoginAccountsSQL, "a.expires_at>")
	for _, status := range []string{service.StatusActive, service.StatusError, service.StatusDisabled} {
		t.Run(status, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			version := time.Now().Truncate(time.Microsecond)
			mock.ExpectQuery(regexp.QuoteMeta(tokenGuardLoginAccountsSQL)).WithArgs("user@example.com").
				WillReturnRows(tokenGuardLoginTestRow(status, version)).RowsWillBeClosed()
			got, err := (&accountRepository{sql: db}).FindTokenGuardLoginAccounts(context.Background(), "  UsEr@Example.COM  ")
			require.NoError(t, err)
			require.Len(t, got, 1)
			require.Equal(t, status, got[0].Status)
			require.Equal(t, "keep error", got[0].ErrorMessage)
			require.False(t, got[0].Schedulable)
			require.Equal(t, int64(11), *got[0].ProxyID)
			require.Equal(t, int64(12), *got[0].ProxyFallbackOriginID)
			require.True(t, got[0].AutoPauseOnExpired)
			require.Equal(t, version.Add(-time.Hour), *got[0].ExpiresAt)
			require.Equal(t, "User@example.com", got[0].Credentials["email"])
			require.Equal(t, "random", got[0].Extra["proxy_mode"])
			require.Equal(t, float64(1), got[0].Extra["nested"].(map[string]any)["v"])
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestAccountTokenGuardLoginFindReadFailures(t *testing.T) {
	for _, test := range []string{"query", "scan", "credentials", "extra", "rows", "close", "empty"} {
		t.Run(test, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			failure := errors.New("login account read failed")
			q := mock.ExpectQuery(regexp.QuoteMeta(tokenGuardLoginAccountsSQL)).WithArgs("user@example.com")
			rows := tokenGuardLoginTestRow(service.StatusDisabled, time.Now())
			switch test {
			case "query":
				q.WillReturnError(failure)
			case "scan":
				rows = sqlmock.NewRows([]string{"id"}).AddRow("bad account")
			case "credentials", "extra":
				credentials, extra := `{}`, `{}`
				if test == "credentials" {
					credentials = `invalid`
				} else {
					extra = `invalid`
				}
				rows = sqlmock.NewRows(tokenGuardLoginTestColumns).AddRow(7, "user@example.com", "openai", "oauth", credentials, extra, nil, service.StatusActive, "", false, time.Now(), nil, false, nil, nil)
			case "rows":
				rows.RowError(0, failure)
			case "close":
				rows.CloseError(failure)
			case "empty":
				rows = sqlmock.NewRows(tokenGuardLoginTestColumns)
			}
			if test != "query" {
				q.WillReturnRows(rows).RowsWillBeClosed()
			}
			got, err := (&accountRepository{sql: db}).FindTokenGuardLoginAccounts(context.Background(), "user@example.com")
			if test == "empty" {
				require.NoError(t, err)
				require.Empty(t, got)
			} else if test == "scan" || test == "credentials" || test == "extra" {
				require.Error(t, err)
			} else {
				require.ErrorIs(t, err, failure)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestAccountTokenGuardLoginCredentialsPreserveProtectionAndQueueOutbox(t *testing.T) {
	for _, predicate := range []string{"a.updated_at=$3", "a.credentials=$4::jsonb", "a.status=$5", "a.schedulable=$6", "a.proxy_id IS NOT DISTINCT FROM $7", "a.deleted_at IS NULL", "a.parent_account_id IS NULL", "INSERT INTO scheduler_outbox", "FROM updated RETURNING account_id", "JOIN queued ON queued.account_id=updated.id"} {
		require.Contains(t, tokenGuardLoginCredentialsSQL, predicate)
	}
	setClause := strings.Split(strings.Split(tokenGuardLoginCredentialsSQL, " SET ")[1], " WHERE ")[0]
	require.Contains(t, setClause, "status=CASE WHEN a.status='error' THEN 'active' ELSE a.status END")
	require.Contains(t, setClause, "error_message=CASE WHEN a.status='error' THEN '' ELSE a.error_message END")
	for _, protected := range []string{"schedulable", "proxy_id", "extra=", "rate_limit", "temp_unschedulable", "expires_at", "group_id"} {
		require.NotContains(t, setClause, protected)
	}
	for _, status := range []string{service.StatusActive, service.StatusError, service.StatusDisabled} {
		t.Run(status, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			version, proxyID := time.Now().Truncate(time.Microsecond), int64(11)
			expected := &service.Account{ID: 7, Status: status, UpdatedAt: version, ProxyID: &proxyID,
				Credentials: map[string]any{"access_token": "old"}, Extra: map[string]any{"proxy_mode": "random"}}
			mock.ExpectQuery(regexp.QuoteMeta(tokenGuardLoginCredentialsSQL)).
				WithArgs(`{"access_token":"new"}`, int64(7), version, `{"access_token":"old"}`, status, false, proxyID, service.SchedulerOutboxEventAccountChanged).
				WillReturnRows(sqlmock.NewRows([]string{"updated_at"}).AddRow(version.Add(time.Microsecond))).RowsWillBeClosed()
			got, err := (&accountRepository{sql: db}).ApplyTokenGuardLoginCredentials(context.Background(), expected, map[string]any{"access_token": "new"})
			require.NoError(t, err)
			require.Equal(t, version.Add(time.Microsecond), got)
			require.Equal(t, status, expected.Status)
			require.False(t, expected.Schedulable)
			require.Equal(t, proxyID, *expected.ProxyID)
			require.Equal(t, "random", expected.Extra["proxy_mode"])
			require.Equal(t, "old", expected.Credentials["access_token"])
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestAccountTokenGuardLoginCredentialsWriteFailures(t *testing.T) {
	for _, test := range []string{"stale", "query", "tail", "close", "scan", "duplicate"} {
		t.Run(test, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			version := time.Now().Truncate(time.Microsecond)
			expected := &service.Account{ID: 7, Status: service.StatusDisabled, UpdatedAt: version, Schedulable: true}
			q := mock.ExpectQuery(regexp.QuoteMeta(tokenGuardLoginCredentialsSQL)).
				WithArgs(`{"access_token":"new"}`, int64(7), version, `{}`, service.StatusDisabled, true, nil, service.SchedulerOutboxEventAccountChanged)
			failure := errors.New("login credentials write failed")
			rows := sqlmock.NewRows([]string{"updated_at"})
			switch test {
			case "stale":
				failure = service.ErrAccountTokenGuardStale
			case "query":
				q.WillReturnError(failure)
			case "tail":
				rows.AddRow(version).AddRow(version).RowError(1, failure)
			case "close":
				rows.AddRow(version).CloseError(failure)
			case "scan":
				rows.AddRow("invalid timestamp")
			case "duplicate":
				rows.AddRow(version).AddRow(version)
			}
			if test != "query" {
				q.WillReturnRows(rows).RowsWillBeClosed()
			}
			_, err = (&accountRepository{sql: db}).ApplyTokenGuardLoginCredentials(context.Background(), expected, map[string]any{"access_token": "new"})
			if test == "scan" || test == "duplicate" {
				require.Error(t, err)
			} else {
				require.ErrorIs(t, err, failure)
			}
			require.Equal(t, service.StatusDisabled, expected.Status)
			require.True(t, expected.Schedulable)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestAccountTokenGuardLoginRejectsInvalidWriteInput(t *testing.T) {
	for _, test := range []string{"account", "credentials", "old_json", "new_json"} {
		t.Run(test, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			expected, credentials := &service.Account{ID: 7}, map[string]any{"access_token": "new"}
			switch test {
			case "account":
				expected = nil
			case "credentials":
				credentials = nil
			case "old_json":
				expected.Credentials = map[string]any{"invalid": make(chan int)}
			case "new_json":
				credentials["invalid"] = make(chan int)
			}
			version, err := (&accountRepository{sql: db}).ApplyTokenGuardLoginCredentials(context.Background(), expected, credentials)
			require.Error(t, err)
			require.True(t, version.IsZero())
			if test == "account" || test == "credentials" {
				require.ErrorIs(t, err, service.ErrAccountTokenGuardStale)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestAccountTokenGuardLoginRejectsObserverBeforeDatabaseAccess(t *testing.T) {
	for _, groups := range [][]int64{nil, {}, {4}} {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		repo := &accountRepository{sql: db}
		ctx := service.WithObserverScope(context.Background(), groups)
		accounts, err := repo.FindTokenGuardLoginAccounts(ctx, "user@example.com")
		require.ErrorIs(t, err, service.ErrObserverScope)
		require.Empty(t, accounts)
		version, err := repo.ApplyTokenGuardLoginCredentials(ctx, &service.Account{ID: 7, GroupIDs: []int64{4}}, map[string]any{"access_token": "new"})
		require.ErrorIs(t, err, service.ErrObserverScope)
		require.True(t, version.IsZero())
		mock.ExpectClose()
		require.NoError(t, db.Close())
		require.NoError(t, mock.ExpectationsWereMet())
	}
}
