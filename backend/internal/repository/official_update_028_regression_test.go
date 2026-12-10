package repository

import (
	"context"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestBulkUpdateOllamaIdentityCleanupHandlesNullBaseURL(t *testing.T) {
	exec := &recordingSQLExecutor{result: rowsAffectedResult(1)}
	repo := newAccountRepositoryWithSQL(nil, exec, nil)
	_, err := repo.BulkUpdate(context.Background(), []int64{17}, service.AccountBulkUpdate{
		Credentials: map[string]any{"base_url": nil},
	})
	require.NoError(t, err)
	query := normalizeSQLWhitespace(exec.execQueries[0])
	require.Contains(t, query, "COALESCE(NOT ("+ollamaCloudBaseURLMatchesSQL("credentials ->> 'base_url'"))
	require.Contains(t, query, "), true)")
}

func TestUpdateOllamaCloudUsageRollsBackWhenOutboxFails(t *testing.T) {
	client, mock := newOllamaCloudUsageRepositoryTestClient(t)
	account := ollamaCloudUsageRepositoryAccount()
	mock.ExpectBegin()
	expectOllamaCloudUsageGroupLock(mock, account, true, `"cipher:wos-session=secret"`, `true`, `null`)
	mock.ExpectExec(`(?s)UPDATE accounts.*ollama_cloud_usage_auto_refresh`).
		WithArgs(`{"ollama_cloud_usage_auto_refresh":false,"ollama_cloud_usage_session":"cipher:wos-session=secret"}`, "key", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO scheduler_outbox")).
		WithArgs(service.SchedulerOutboxEventAccountChanged, account.ID, nil, nil, sqlmock.AnyArg()).
		WillReturnError(context.DeadlineExceeded)
	mock.ExpectRollback()
	repo := newAccountRepositoryWithSQL(client, nil, nil)
	require.ErrorIs(t, repo.DisableOllamaCloudUsageAutoRefresh(context.Background(), account), context.DeadlineExceeded)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestSchedulerProjectionPreservesProtocolAndUsageState(t *testing.T) {
	credentials := map[string]any{
		"account_mode": "coding", "api_protocol": "responses",
		"api_base_urls": map[string]any{"responses": "https://relay.example.test/v1"},
	}
	projected := &service.Account{Platform: service.PlatformMiniMax, Credentials: filterSchedulerCredentials(credentials)}
	require.Equal(t, "responses", projected.GetAPIProtocol())
	require.Equal(t, credentials, projected.Credentials)
	state := map[string]any{service.OllamaCloudUsageSnapshotExtraKey: map[string]any{"used_percent": 100},
		"grok_usage_snapshot": map[string]any{"used": 99}}
	require.Equal(t, state, filterSchedulerExtra(state))
}
