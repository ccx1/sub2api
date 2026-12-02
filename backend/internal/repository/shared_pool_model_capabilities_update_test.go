//go:build unit

package repository

import (
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSharedModelCapabilitiesUpdateCommitsOrRollsBack(t *testing.T) {
	for _, names := range [][]string{{"vision-a"}, {}} {
		for _, fail := range []bool{false, true} {
			repo, mock := newSharedDailyCooldownRepository(t)
			input := service.SharedPoolAccountUpdate{Name: "updated", Concurrency: 3, ImageInputModels: &names}
			expectSharedDailyCooldownLock(mock).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(41))
			expectSharedDailyCooldownProfile(mock, input)
			expectSharedDailyCooldownOutbox(mock).WillReturnResult(sqlmock.NewResult(1, 1))
			write := mock.ExpectExec(regexp.QuoteMeta(`UPDATE accounts SET extra=COALESCE(extra,'{}'::jsonb)||jsonb_build_object($2::text,$3::jsonb) WHERE id=$1`)).WithArgs(int64(41), service.ImageInputModelsExtraKey, sqlmock.AnyArg())
			writeErr := errors.New("model capability write failed")
			if fail {
				write.WillReturnError(writeErr)
				mock.ExpectRollback()
			} else {
				write.WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			}
			err := repo.UpdateSharedAccount(t.Context(), 7, 41, input)
			if fail {
				require.ErrorIs(t, err, writeErr)
			} else {
				require.NoError(t, err)
			}
		}
	}
}
