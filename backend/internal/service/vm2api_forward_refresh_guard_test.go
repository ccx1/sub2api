//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestVM2APILateOAuthRefreshCannotRestoreLocalCredentials(t *testing.T) {
	for _, platform := range []string{PlatformOpenAI, PlatformAnthropic} {
		t.Run(platform, func(t *testing.T) {
			selected := &Account{ID: 901, Platform: platform, Type: AccountTypeOAuth, Status: StatusActive, Credentials: map[string]any{"access_token": "before", "refresh_token": "before-refresh"}}
			repo := &refreshAPIAccountRepo{account: selected}
			executor := &refreshAPIExecutorStub{needsRefresh: true, credentials: map[string]any{"access_token": "late-local", "refresh_token": "late-refresh"}, onRefresh: func() {
				latest := *selected
				latest.Extra = map[string]any{"execution_mode": "vm2api", "vm2api_connection_id": "primary"}
				latest.Credentials = map[string]any{}
				repo.account = &latest
			}}
			_, err := NewOAuthRefreshAPI(repo, nil).RefreshIfNeeded(context.Background(), selected, executor, time.Hour)
			require.ErrorIs(t, err, ErrVM2APIDirectExecution)
			require.Equal(t, 1, executor.refreshCalls)
			require.Zero(t, repo.updateCredentialsCalls)
			require.Empty(t, repo.account.Credentials)
		})
	}
}

func TestVM2APIAccountModeRereadBlocksOldOAuthTask(t *testing.T) {
	selected := &Account{ID: 902, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive}
	latest := *selected
	latest.Extra = map[string]any{"execution_mode": "vm2api", "vm2api_connection_id": "primary"}
	repo := &refreshAPIAccountRepo{account: &latest}
	executor := &refreshAPIExecutorStub{needsRefresh: true}
	_, err := NewOAuthRefreshAPI(repo, nil).RefreshIfNeeded(context.Background(), selected, executor, time.Hour)
	require.ErrorIs(t, err, ErrVM2APIDirectExecution)
	require.Zero(t, executor.refreshCalls)
}
