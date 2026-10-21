package repository

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func excelGrantRepoFixture(t *testing.T) (*openAIExcelOAuthRepository, sqlmock.Sqlmock, *service.Account) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	a := &service.Account{ID: 17, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Credentials: map[string]any{"client_id": openai.ClientID, "chatgpt_account_id": "workspace", "access_token": "primary-at", "refresh_token": "primary-rt"}}
	return &openAIExcelOAuthRepository{db: db}, mock, a
}

func expectExcelAccountLock(t *testing.T, mock sqlmock.Sqlmock, a *service.Account) {
	t.Helper()
	raw, err := json.Marshal(a.Credentials)
	require.NoError(t, err)
	mock.ExpectQuery("SELECT platform,type,credentials FROM accounts.*FOR UPDATE").WithArgs(a.ID).WillReturnRows(sqlmock.NewRows([]string{"platform", "type", "credentials"}).AddRow(a.Platform, a.Type, raw))
}

func TestExcelGrantCASConflictDoesNotChangeDiagnosisOrScheduler(t *testing.T) {
	r, mock, a := excelGrantRepoFixture(t)
	mock.ExpectBegin()
	expectExcelAccountLock(t, mock, a)
	mock.ExpectExec("UPDATE openai_excel_oauth_credentials.*revision=\\$2").WithArgs(a.ID, "old", "encrypted", "new", service.OpenAIExcelAccountBinding(a)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	changed, err := r.MutateExcelGrant(context.Background(), service.OpenAIExcelGrantMutation{AccountID: a.ID, ExpectedRevision: "old", Binding: service.OpenAIExcelAccountBinding(a), Record: &service.OpenAIExcelGrantRecord{Revision: "new", Ciphertext: "encrypted", AccountBinding: service.OpenAIExcelAccountBinding(a)}})
	require.NoError(t, err)
	require.False(t, changed)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestExcelGrantSaveAndOutboxCommitAtomically(t *testing.T) {
	for _, failure := range []bool{false, true} {
		t.Run(map[bool]string{false: "commit", true: "outbox failure"}[failure], func(t *testing.T) {
			r, mock, a := excelGrantRepoFixture(t)
			binding := service.OpenAIExcelAccountBinding(a)
			mock.ExpectBegin()
			expectExcelAccountLock(t, mock, a)
			mock.ExpectExec("INSERT INTO openai_excel_oauth_credentials.*ON CONFLICT").WithArgs(a.ID, "encrypted", "revision", binding).WillReturnResult(sqlmock.NewResult(1, 1))
			mock.ExpectExec("UPDATE accounts SET extra=jsonb_set.*updated_at=NOW\\(\\) WHERE id=\\$1").WithArgs(a.ID, sqlmock.AnyArg(), true).WillReturnResult(sqlmock.NewResult(0, 1))
			outbox := mock.ExpectExec("INSERT INTO scheduler_outbox")
			if failure {
				outbox.WillReturnError(errors.New("offline"))
				mock.ExpectRollback()
			} else {
				outbox.WillReturnResult(sqlmock.NewResult(1, 1))
				mock.ExpectCommit()
			}
			changed, err := r.MutateExcelGrant(context.Background(), service.OpenAIExcelGrantMutation{AccountID: a.ID, Binding: binding, Ready: true, Record: &service.OpenAIExcelGrantRecord{Revision: "revision", Ciphertext: "encrypted", AccountBinding: binding}, State: service.ExcelBPSGrantState(123)})
			require.Equal(t, !failure, changed)
			require.Equal(t, failure, err != nil)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

type excelPreservedPrimary struct{}

func (excelPreservedPrimary) Match(v driver.Value) bool {
	text, ok := v.(string)
	if !ok {
		return false
	}
	var got map[string]any
	return json.Unmarshal([]byte(text), &got) == nil && got["refresh_token"] == "primary-rt" && got["access_token"] == "primary-at" && got["expires_at"] != nil
}

func TestPrimaryExcel401PreservesRTAndAdministrativeState(t *testing.T) {
	r, mock, a := excelGrantRepoFixture(t)
	a.Credentials["client_id"] = openai.ExcelClientID
	mock.ExpectBegin()
	expectExcelAccountLock(t, mock, a)
	mock.ExpectExec("UPDATE accounts SET credentials=\\$2::jsonb,updated_at=NOW\\(\\) WHERE id=\\$1").WithArgs(a.ID, excelPreservedPrimary{}).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE accounts SET extra=jsonb_set.*updated_at=NOW\\(\\) WHERE id=\\$1").WithArgs(a.ID, sqlmock.AnyArg(), false).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO scheduler_outbox").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	changed, err := r.RejectPrimaryExcelAccessToken(context.Background(), a.ID, "primary-at")
	require.NoError(t, err)
	require.True(t, changed)
	require.NoError(t, mock.ExpectationsWereMet())
}
