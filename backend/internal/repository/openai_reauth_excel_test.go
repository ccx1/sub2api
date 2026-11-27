package repository

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestReauthExcelPreservesLocalBindingAndLateWriterFence(t *testing.T) {
	for _, scenario := range []string{"success", "newer grant", "grant write failure"} {
		t.Run(scenario, func(t *testing.T) {
			old, mock, account := excelGrantRepoFixture(t)
			r := &openAIOAuthReauthRepository{db: old.db}
			task := &service.OpenAIOAuthReauthTaskRecord{ID: 8, AccountID: account.ID, WorkerID: "worker", CreatedAt: time.Now()}
			raw, err := json.Marshal(account.Credentials)
			require.NoError(t, err)
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT a.id FROM accounts a JOIN openai_oauth_reauth_tasks").WithArgs(task.ID, task.WorkerID, account.ID, string(raw)).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(account.ID))
			mock.ExpectQuery("SELECT EXISTS").WithArgs(account.ID, task.CreatedAt).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(scenario == "newer grant"))
			if scenario != "newer grant" {
				write := mock.ExpectExec("INSERT INTO openai_excel_oauth_credentials.*revision,account_binding").WithArgs(account.ID, "encrypted", sqlmock.AnyArg(), service.OpenAIExcelAccountBinding(account))
				if scenario == "grant write failure" {
					write.WillReturnError(errors.New("storage unavailable"))
				} else {
					write.WillReturnResult(sqlmock.NewResult(1, 1))
				}
			}
			if scenario == "success" {
				mock.ExpectExec("UPDATE openai_oauth_reauth_tasks SET").WithArgs(task.ID).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec("UPDATE accounts SET extra=COALESCE").WithArgs(account.ID).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec("UPDATE accounts SET extra=jsonb_set").WithArgs(account.ID, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec("INSERT INTO scheduler_outbox").WillReturnResult(sqlmock.NewResult(1, 1))
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}
			changed, err := r.ApplyExcelCredentials(context.Background(), task, account.Credentials, "encrypted")
			require.Equal(t, scenario == "success", changed)
			require.Equal(t, scenario == "grant write failure", err != nil)
			require.Equal(t, "primary-rt", account.Credentials["refresh_token"])
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
