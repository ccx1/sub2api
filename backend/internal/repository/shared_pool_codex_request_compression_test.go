//go:build unit

package repository

import (
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"regexp"
	"testing"
)

func TestSharedCodexRequestCompressionTransaction(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		for _, failure := range []string{"", "write", "commit"} {
			t.Run(map[bool]string{false: "off", true: "on"}[enabled]+failure, func(t *testing.T) {
				repo, mock := newSharedDailyCooldownRepository(t)
				in := service.SharedPoolAccountUpdate{Name: "updated", Concurrency: 2, CodexRequestCompression: new(enabled)}
				expectSharedDailyCooldownLock(mock).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(41))
				expectSharedDailyCooldownProfile(mock, in)
				expectSharedDailyCooldownOutbox(mock).WillReturnResult(sqlmock.NewResult(1, 1))
				write := mock.ExpectExec(regexp.QuoteMeta(`UPDATE accounts SET extra=COALESCE(extra,'{}'::jsonb)||jsonb_build_object($2::text,$3::boolean) WHERE id=$1`)).WithArgs(int64(41), "codex_request_compression", enabled)
				cause := errors.New("synthetic " + failure)
				if failure == "write" {
					write.WillReturnError(cause)
					mock.ExpectRollback()
				} else {
					write.WillReturnResult(sqlmock.NewResult(0, 1))
					if failure == "commit" {
						mock.ExpectCommit().WillReturnError(cause)
					} else {
						mock.ExpectCommit()
					}
				}
				err := repo.UpdateSharedAccount(t.Context(), 7, 41, in)
				if failure == "" {
					require.NoError(t, err)
				} else {
					require.ErrorIs(t, err, cause)
				}
				require.NoError(t, mock.ExpectationsWereMet())
			})
		}
	}
}
