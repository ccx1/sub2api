//go:build unit

package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestSharedPoolExclusiveCountReturnsOnlyAggregate(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	repo := &sharedPoolRepository{db: db}
	query := `(?s)SELECT COUNT\(\*\) FROM exclusive_account_grants.*s.exclusive_mode AND a.deleted_at IS NULL AND g.revoked_at IS NULL.*g.expires_at>NOW\(\)`
	mock.ExpectQuery(query).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(7))
	count, err := repo.CountExclusiveAccounts(context.Background())
	require.NoError(t, err)
	require.Equal(t, int64(7), count)
	mock.ExpectQuery(query).WillReturnError(errors.New("database unavailable"))
	_, err = repo.CountExclusiveAccounts(context.Background())
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}
