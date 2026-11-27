package keyrisk

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestLocalKeyRiskStartsDisabledWithoutScanningUsage(t *testing.T) {
	require.False(t, DefaultConfig().Enabled)
	require.False(t, DefaultConfig().AutoEmail)
	require.False(t, DefaultConfig().AgeEmail)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.ExpectQuery("SELECT config FROM key_risk_control WHERE singleton").
		WillReturnRows(sqlmock.NewRows([]string{"config"}).AddRow(`{}`))
	require.NoError(t, (&Service{DB: db}).RunOnce(context.Background()))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestLocalKeyRiskWhitelistTransactionPreservesUnrelatedPolicy(t *testing.T) {
	for _, failure := range []string{"", "stale", "write", "commit"} {
		t.Run(failure, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			mock.ExpectBegin()
			query := mock.ExpectQuery("(?s)SELECT k.id,k.user_id.*FOR UPDATE OF e,k").WithArgs(int64(7), int64(2))
			if failure == "stale" {
				query.WillReturnError(sql.ErrNoRows)
				mock.ExpectRollback()
			} else {
				query.WillReturnRows(sqlmock.NewRows([]string{"id", "user_id"}).AddRow(11, 3))
				write := mock.ExpectQuery("(?s)UPDATE api_keys SET ip_whitelist=.*RETURNING key").WithArgs(`["192.0.2.0/24"]`, int64(11), int64(3))
				if failure == "write" {
					write.WillReturnError(errors.New("write failed"))
					mock.ExpectRollback()
				} else {
					write.WillReturnRows(sqlmock.NewRows([]string{"key"}).AddRow("fixture-key"))
					commit := mock.ExpectCommit()
					if failure == "commit" {
						commit.WillReturnError(errors.New("commit failed"))
					}
				}
			}
			key, err := (&Service{DB: db}).RestrictIPWhitelist(context.Background(), 7, 2, []string{"192.0.2.0/24"})
			if failure == "" {
				require.NoError(t, err)
				require.Equal(t, "fixture-key", key)
			} else {
				require.Error(t, err)
				require.Empty(t, key)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
