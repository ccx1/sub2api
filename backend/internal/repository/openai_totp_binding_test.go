//go:build unit

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestTOTPBindingCASRequiresDurableCommit(t *testing.T) {
	for _, affected := range []int64{0, 1} {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		repo := &openAIOAuthReauthRepository{db: db}
		mock.ExpectBegin()
		mock.ExpectExec("SET LOCAL synchronous_commit = on").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectExec("(?s)UPDATE openai_totp_rotations.*binding_verified=TRUE.*state='verifying'.*END=\\$3").
			WithArgs(int64(7), "owner", "expected-encrypted", "bound-encrypted").WillReturnResult(sqlmock.NewResult(0, affected))
		if affected == 1 {
			mock.ExpectCommit()
		} else {
			mock.ExpectRollback()
		}
		err = repo.BindTOTPRotation(context.Background(), 7, "owner", "expected-encrypted", "bound-encrypted")
		if affected == 1 {
			require.NoError(t, err)
		} else {
			require.Error(t, err)
		}
		require.NoError(t, mock.ExpectationsWereMet())
		_ = db.Close()
	}
}

func TestTOTPRecoveryImportNeverOverwritesConfiguredAccount(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectExec("(?s)INSERT INTO openai_oauth_reauth_configs.*ON CONFLICT \\(account_id\\) DO NOTHING").
		WithArgs(int64(42), "synthetic@example.test", "password_totp", "local_worker", "account", nil, "password-encrypted", "binding-encrypted", "").
		WillReturnResult(sqlmock.NewResult(0, 0))
	repo := &openAIOAuthReauthRepository{db: db}
	err = repo.InsertTOTPRecoveryConfig(context.Background(), &service.OpenAIOAuthReauthStoredConfig{
		AccountID: 42, LoginEmail: "synthetic@example.test", CredentialMode: "password_totp", Engine: "local_worker", ProxySource: "account",
		PasswordCiphertext: "password-encrypted", TOTPSecretCiphertext: "binding-encrypted",
	})
	require.ErrorContains(t, err, "unconfigured")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestTOTPFinishRequiresFreshVerifiedBindingAndPromotesSelectedFactor(t *testing.T) {
	for _, tc := range []struct {
		name, action, worker string
		verified             bool
	}{
		{"unverified", "rotate", "owner", false}, {"stale worker", "rotate", "other", true},
		{"verified candidate", "rotate", "owner", true}, {"verified previous", "verify_old", "owner", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			stamp := time.Now().UTC()
			mock.ExpectBegin()
			mock.ExpectExec("SET LOCAL synchronous_commit = on").WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectQuery("(?s)SELECT c.updated_at.*FOR UPDATE OF c").WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"updated_at"}).AddRow(stamp))
			mock.ExpectQuery("(?s)SELECT task_id, account_id.*WHERE task_id=\\$1 FOR UPDATE").WithArgs(int64(7)).
				WillReturnRows(sqlmock.NewRows([]string{"task_id", "account_id", "state", "action", "worker_id", "candidate_ciphertext", "config_updated_at", "error_code", "updated_at", "previous_ciphertext", "password_ciphertext", "login_email", "binding_verified"}).
					AddRow(int64(7), int64(42), "verifying", tc.action, "owner", "candidate-encrypted", stamp, "", stamp, "previous-encrypted", "password-encrypted", "synthetic@example.test", tc.verified))
			valid := tc.verified && tc.worker == "owner"
			if valid {
				selected := "candidate-encrypted"
				if tc.action == "verify_old" {
					selected = "previous-encrypted"
				}
				mock.ExpectExec("(?s)UPDATE openai_totp_rotations SET state").WithArgs(int64(7), "succeeded", "").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec("(?s)UPDATE openai_oauth_reauth_configs SET totp_secret_ciphertext").WithArgs(int64(42), selected).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec("(?s)UPDATE openai_oauth_reauth_tasks SET status").WithArgs(int64(7), "succeeded", "").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}
			err = (&openAIOAuthReauthRepository{db: db}).FinishTOTPRotation(context.Background(), 7, tc.worker, true, "")
			if valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
