package repository

import (
	"context"
	"regexp"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUpstreamGroupSyncSnapshotWritesOptionalFieldsAndOutboxInOneTransaction(t *testing.T) {
	for _, failure := range []bool{false, true} {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
		t.Cleanup(func() { _ = client.Close() })
		account := &service.Account{ID: 81, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
			Credentials: map[string]any{"api_key": "fixture"}, Extra: map[string]any{
				service.UpstreamBillingProbeEnabledExtraKey: true, service.UpstreamBillingGroupSyncEnabledExtraKey: true}}
		group := service.BillingGroupInfo{Name: "Upstream", Description: "notes"}
		status := service.UpstreamBillingProbeStatusOK
		if failure {
			status = service.UpstreamBillingProbeStatusFailed
			group = service.BillingGroupInfo{}
		}
		mock.ExpectBegin()
		mock.ExpectExec(`(?s)UPDATE accounts.*name = CASE WHEN extra @>.*THEN COALESCE\(NULLIF\(\$11, ''\), name\).*notes = CASE.*THEN COALESCE\(NULLIF\(\$12, ''\), notes\).*LOWER\(BTRIM\(COALESCE\(extra ->> 'execution_mode', 'local'\)\)\) <> 'vm2api'`).
			WithArgs(sqlmock.AnyArg(), int64(81), service.PlatformOpenAI, service.AccountTypeAPIKey, `{"api_key":"fixture"}`, nil, "null", "true", "null", nil, group.Name, group.Description).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec(regexp.QuoteMeta("INSERT INTO scheduler_outbox")).WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectCommit()
		repo := newAccountRepositoryWithSQL(client, db, nil)
		err = repo.UpdateUpstreamBillingProbeSnapshot(context.Background(), account, &service.UpstreamBillingProbeSnapshot{Status: status}, nil, service.BillingGroupInfo{Name: "Upstream", Description: "notes"})
		require.NoError(t, err)
		require.NoError(t, mock.ExpectationsWereMet())
	}
}

func TestBulkUpstreamGroupSyncConcurrentVMChangeRollsBackEveryTarget(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })
	enabled := true
	mock.ExpectBegin()
	mock.ExpectExec(`(?s)UPDATE accounts.*WHERE id = ANY\(\$2\).*AND type = \$3.*LOWER\(BTRIM\(COALESCE\(extra ->> 'execution_mode', 'local'\)\)\) <> 'vm2api'`).
		WithArgs(sqlmock.AnyArg(), `{1,2}`, service.AccountTypeAPIKey).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectRollback()
	rows, err := newAccountRepositoryWithSQL(client, db, nil).BulkUpdate(context.Background(), []int64{1, 2}, service.AccountBulkUpdate{GroupSyncEnabled: &enabled})
	require.Zero(t, rows)
	require.ErrorIs(t, err, service.ErrUpstreamBillingProbeAccountInvalid)
	require.NoError(t, mock.ExpectationsWereMet())
}
