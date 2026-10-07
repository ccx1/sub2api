package repository

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestAccountTokenGuardOrphanPruningUsesOnlyAccountExistence(t *testing.T) {
	require.Contains(t, tokenGuardPruneDeletedSQL, "a.id = state.account_id AND a.deleted_at IS NULL")
	for _, excluded := range []string{"status", "schedulable", "group", "platform", "events"} {
		require.NotContains(t, tokenGuardPruneDeletedSQL, excluded)
	}
	for _, affected := range []int64{2, 0} {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		repo := &accountTokenGuardRepository{db: db}
		mock.ExpectExec(regexp.QuoteMeta(tokenGuardPruneDeletedSQL)).WillReturnResult(sqlmock.NewResult(0, affected))
		require.NoError(t, repo.PruneDeletedAccountStates(context.Background()))
		require.NoError(t, mock.ExpectationsWereMet())
		db.Close()
	}
}

func TestAccountTokenGuardOrphanPruningPropagatesDatabaseFailure(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	want := errors.New("database unavailable")
	mock.ExpectExec(regexp.QuoteMeta(tokenGuardPruneDeletedSQL)).WillReturnError(want)
	require.ErrorIs(t, (&accountTokenGuardRepository{db: db}).PruneDeletedAccountStates(context.Background()), want)
	require.NoError(t, mock.ExpectationsWereMet())
}
