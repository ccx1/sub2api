package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestVM2APIDiscoverySkipsLockedAccountAndContinues(t *testing.T) {
	for _, firstError := range []error{&pq.Error{Code: "55P03"}, errors.New("broken account")} {
		t.Run(firstError.Error(), func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			mock.ExpectBegin()
			expectVM2APIFeatureRead(mock, true)
			mock.ExpectQuery(`SELECT .* FROM accounts WHERE id=\$1 FOR UPDATE NOWAIT`).WithArgs(int64(1)).WillReturnError(firstError)
			mock.ExpectRollback()
			mock.ExpectBegin()
			expectVM2APIFeatureRead(mock, true)
			mock.ExpectQuery(`SELECT .* FROM accounts WHERE id=\$1 FOR UPDATE NOWAIT`).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			mock.ExpectQuery(`SELECT .* FROM vm2api_account_bindings WHERE account_id=\$1 FOR UPDATE NOWAIT`).WithArgs(int64(2)).WillReturnRows(vm2apiBindingRows())
			mock.ExpectCommit()
			err = (&vm2apiRepository{db: db}).refreshDiscoveredAccounts(context.Background(), []int64{1, 2})
			if _, locked := firstError.(*pq.Error); locked {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, firstError)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestVM2APIDiscoveryHonorsCancellationBeforeNextAccount(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, (&vm2apiRepository{db: db}).refreshDiscoveredAccounts(ctx, []int64{1}), context.Canceled)
	require.NoError(t, mock.ExpectationsWereMet())
}
