package repository

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestExcelTaskCallbackChecksLeaseAndManualStateBeforeSavingGrant(t *testing.T) {
	r, mock, a := excelGrantRepoFixture(t)
	mock.ExpectBegin()
	expectExcelAccountLock(t, mock, a)
	mock.ExpectExec("UPDATE openai_excel_oauth_tasks.*status='succeeded'.*").WithArgs(int64(88), a.ID, "worker", "old", service.OpenAIExcelAccountBinding(a)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	changed, err := r.MutateExcelGrant(context.Background(), service.OpenAIExcelGrantMutation{TaskID: 88, WorkerID: "worker", AccountID: a.ID, ExpectedRevision: "old", Binding: service.OpenAIExcelAccountBinding(a), Record: &service.OpenAIExcelGrantRecord{Revision: "new", Ciphertext: "cipher"}})
	require.NoError(t, err)
	require.False(t, changed)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestExcelTaskClaimUsesRowLockAndSnapshotsGrantAndConfig(t *testing.T) {
	r, mock, a := excelGrantRepoFixture(t)
	raw, err := json.Marshal(a.Credentials)
	require.NoError(t, err)
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE openai_excel_oauth_tasks.*lease_until<NOW").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("(?s)SELECT a.id.*15 minutes.*FOR UPDATE OF a SKIP LOCKED").WillReturnRows(sqlmock.NewRows([]string{"id", "platform", "type", "credentials", "ciphertext", "config_revision", "grant_revision"}).AddRow(a.ID, a.Platform, a.Type, raw, "encrypted-login", "config-v1", "grant-v1"))
	mock.ExpectQuery("(?s)INSERT INTO openai_excel_oauth_tasks.*12 minutes.*RETURNING id").WithArgs(a.ID, "worker", "grant-v1", service.OpenAIExcelAccountBinding(a), "config-v1").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(88))
	mock.ExpectCommit()
	task, err := r.ClaimExcelTask(context.Background(), "worker")
	require.NoError(t, err)
	require.Equal(t, "grant-v1", task.ExpectedRevision)
	require.Equal(t, "config-v1", task.ConfigRevision)
	require.EqualValues(t, 88, task.ID)
	rendered, err := json.Marshal(task)
	require.NoError(t, err)
	require.NotContains(t, string(rendered), "encrypted-login")
	require.NotContains(t, string(rendered), "grant-v1")
	require.NoError(t, mock.ExpectationsWereMet())
}
