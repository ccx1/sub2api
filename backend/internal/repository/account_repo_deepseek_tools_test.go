//go:build unit

package repository

import (
	"context"
	"errors"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestDeepseekProbeMarkerCASAndTransactionalOutbox(t *testing.T) {
	for _, scenario := range []string{"changed identity", "saved", "cleared", "outbox failure"} {
		t.Run(scenario, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
			t.Cleanup(func() { _ = client.Close() })
			repo := newAccountRepositoryWithSQL(client, db, nil)
			account := &service.Account{ID: 7, Platform: service.PlatformDeepseek, Type: service.AccountTypeAPIKey, Credentials: map[string]any{"base_url": "https://captured.invalid"}}
			var marker *bool
			if scenario != "cleared" {
				marker = new(true)
			}
			mock.ExpectBegin()
			write := mock.ExpectExec(`UPDATE accounts SET extra = .*WHERE id = \$1.*platform = 'deepseek'.*credentials = \$2::jsonb AND proxy_id IS NOT DISTINCT FROM \$3`)
			if marker == nil {
				write.WithArgs(int64(7), `{"base_url":"https://captured.invalid"}`, nil, `{}`)
			} else {
				write.WithArgs(int64(7), `{"base_url":"https://captured.invalid"}`, nil, `{}`, true)
			}
			rows := int64(1)
			if scenario == "changed identity" {
				rows = 0
			}
			write.WillReturnResult(sqlmock.NewResult(0, rows))
			if rows == 0 {
				mock.ExpectRollback()
			} else {
				outbox := mock.ExpectExec("INSERT INTO scheduler_outbox")
				if scenario == "outbox failure" {
					outbox.WillReturnError(errors.New("outbox unavailable"))
					mock.ExpectRollback()
				} else {
					outbox.WillReturnResult(sqlmock.NewResult(1, 1))
					mock.ExpectCommit()
				}
			}
			err = repo.UpdateDeepseekToolsSupport(context.Background(), account, marker)
			if scenario == "outbox failure" {
				require.ErrorContains(t, err, "outbox unavailable")
			} else {
				require.NoError(t, err)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
