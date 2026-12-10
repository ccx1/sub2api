package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestOpenAICredentialHealthConditionalWriteAndOutbox(t *testing.T) {
	for _, affected := range []int64{0, 1} {
		exec := &recordingSQLExecutor{result: rowsAffectedResult(affected)}
		repo := newAccountRepositoryWithSQL(nil, exec, nil)
		a := &service.Account{ID: 12, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
			Status: service.StatusActive, Schedulable: true, UpdatedAt: time.Now(), Credentials: map[string]any{"access_token": "fixture"}}
		applied, err := repo.SetOpenAICredentialHealthIfUnchanged(context.Background(), a, service.OpenAICredentialHealthMutation{Cooldown: time.Minute, Message: "fixture"})
		require.NoError(t, err)
		require.Equal(t, affected == 1, applied)
		require.Len(t, exec.execQueries, 1)
		query := normalizeSQLWhitespace(exec.execQueries[0])
		for _, constraint := range []string{"a.platform = $5", "a.type = $6", "a.status = $7", "a.schedulable = $8", "a.credentials = $10::jsonb", "a.proxy_id IS NOT DISTINCT FROM $11", "a.updated_at = $12", "INSERT INTO scheduler_outbox", "FROM updated", "NOW()"} {
			require.Contains(t, query, constraint)
		}
		require.NotContains(t, query, "SET credentials")
	}
}

func TestOpenAICredentialHealthRejectsMissingRevisionAndWriteFailure(t *testing.T) {
	exec := &recordingSQLExecutor{err: errors.New("fixture database failure")}
	repo := newAccountRepositoryWithSQL(nil, exec, nil)
	a := &service.Account{ID: 12, Platform: service.PlatformOpenAI}
	applied, err := repo.SetOpenAICredentialHealthIfUnchanged(context.Background(), a, service.OpenAICredentialHealthMutation{})
	require.NoError(t, err)
	require.False(t, applied)
	require.Empty(t, exec.execQueries)
	a.UpdatedAt = time.Now()
	applied, err = repo.SetOpenAICredentialHealthIfUnchanged(context.Background(), a, service.OpenAICredentialHealthMutation{})
	require.Error(t, err)
	require.False(t, applied)
}

func TestOpenAICredentialCooldownClearRequiresExactValidatedSnapshot(t *testing.T) {
	until := time.Now().Add(time.Hour)
	expected := &service.Account{ID: 12, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
		Status: service.StatusActive, Schedulable: true, UpdatedAt: time.Now(), Credentials: map[string]any{"access_token": "fixture"},
		TempUnschedulableUntil: &until, TempUnschedulableReason: "Authentication failed (401): fixture"}
	for _, affected := range []int64{0, 1} {
		exec := &recordingSQLExecutor{result: rowsAffectedResult(affected)}
		repo := newAccountRepositoryWithSQL(nil, exec, nil)
		applied, err := repo.ClearOpenAICredentialCooldownIfUnchanged(context.Background(), expected)
		require.NoError(t, err)
		require.Equal(t, affected == 1, applied)
		require.Len(t, exec.execQueries, 1)
		query := normalizeSQLWhitespace(exec.execQueries[0])
		for _, guard := range []string{"a.status = 'active'", "a.schedulable IS TRUE", "a.credentials = $2::jsonb", "a.proxy_id IS NOT DISTINCT FROM $3", "a.updated_at = $4", "a.temp_unschedulable_until = $6", "a.temp_unschedulable_reason = $7", "INSERT INTO scheduler_outbox"} {
			require.Contains(t, query, guard)
		}
		require.NotContains(t, query, "schedulable = TRUE", "验证通过不能复活人工停用")
	}
}
