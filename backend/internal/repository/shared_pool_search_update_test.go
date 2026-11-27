//go:build unit

package repository

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSharedPoolSearchUpdateCommitsOrRollsBackWithProfile(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "commit", true: "rollback"}[fail], func(t *testing.T) {
			repo, mock := newSharedDailyCooldownRepository(t)
			input := service.SharedPoolAccountUpdate{Name: "updated", Concurrency: 3, WebSearchEmulation: new("disabled")}
			expectSharedDailyCooldownLock(mock).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(41))
			expectSharedDailyCooldownProfile(mock, input)
			expectSharedDailyCooldownOutbox(mock).WillReturnResult(sqlmock.NewResult(1, 1))
			write := mock.ExpectExec(regexp.QuoteMeta(`UPDATE accounts SET extra=COALESCE(extra,'{}'::jsonb)||jsonb_build_object($2::text,$3::text) WHERE id=$1`)).WithArgs(int64(41), "web_search_emulation", "disabled")
			writeErr := errors.New("search configuration write failed")
			if fail {
				write.WillReturnError(writeErr)
				mock.ExpectRollback()
			} else {
				write.WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			}
			err := repo.UpdateSharedAccount(context.Background(), 7, 41, input)
			if fail {
				require.ErrorIs(t, err, writeErr)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
