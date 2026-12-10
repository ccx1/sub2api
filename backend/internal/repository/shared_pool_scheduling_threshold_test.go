//go:build unit

package repository

import (
	"encoding/json"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSharedSchedulingAndSessionTransactionCommitOrRollback(t *testing.T) {
	for _, threshold := range []string{`null`, `100`} {
		for _, failure := range []string{"", "threshold", "session", "outbox", "commit"} {
			t.Run(threshold+failure, func(t *testing.T) {
				repo, mock := newSharedDailyCooldownRepository(t)
				in := service.SharedPoolAccountUpdate{Name: "updated", Concurrency: 2, AccountSchedulingThreshold: json.RawMessage(threshold), OpenAIChatSessionID: new(false)}
				expectSharedDailyCooldownLock(mock).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(41))
				expectSharedDailyCooldownProfile(mock, in)
				failureErr := errors.New("synthetic " + failure)
				outbox := expectSharedDailyCooldownOutbox(mock)
				if failure == "outbox" {
					outbox.WillReturnError(failureErr)
					mock.ExpectRollback()
					require.ErrorIs(t, repo.UpdateSharedAccount(t.Context(), 7, 41, in), failureErr)
					return
				}
				outbox.WillReturnResult(sqlmock.NewResult(1, 1))
				write := mock.ExpectExec(regexp.QuoteMeta(`UPDATE accounts SET credentials=COALESCE(credentials,'{}'::jsonb)||jsonb_build_object($2::text,$3::jsonb) WHERE id=$1`)).WithArgs(int64(41), "account_scheduling_threshold", threshold)
				if failure == "threshold" {
					write.WillReturnError(failureErr)
					mock.ExpectRollback()
				} else {
					write.WillReturnResult(sqlmock.NewResult(0, 1))
					write = mock.ExpectExec(regexp.QuoteMeta(`UPDATE accounts SET extra=COALESCE(extra,'{}'::jsonb)||jsonb_build_object($2::text,$3::boolean) WHERE id=$1`)).WithArgs(int64(41), service.OpenAIChatSessionIDExtraKey, false)
					if failure == "session" {
						write.WillReturnError(failureErr)
						mock.ExpectRollback()
					} else {
						write.WillReturnResult(sqlmock.NewResult(0, 1))
						if failure == "commit" {
							mock.ExpectCommit().WillReturnError(failureErr)
						} else {
							mock.ExpectCommit()
						}
					}
				}
				err := repo.UpdateSharedAccount(t.Context(), 7, 41, in)
				if failure == "" {
					require.NoError(t, err)
				} else {
					require.ErrorIs(t, err, failureErr)
				}
			})
		}
	}
}
