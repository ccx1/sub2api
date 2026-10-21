package service

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

type guardLoginImportRepository struct{ *importOptionsAccountRepo }

func (r *guardLoginImportRepository) Create(ctx context.Context, account *Account) error {
	account.ID = 100
	return r.importOptionsAccountRepo.Create(ctx, account)
}

func TestAccountTokenGuardLoginCreatesThroughExistingImportDefaultsWithoutGroups(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled, settings.ProxyMode = true, "random"
	settings.CodexTicketEnabled = false
	settings.Extra = map[string]any{RandomProxyPoolScopeExtraKey: "all", RandomProxyEmptyPoolPolicyExtraKey: "reject"}
	admin, repo := accountImportDefaultTestService(t, settings)
	admin.accountRepo = &guardLoginImportRepository{repo}
	svc, _, _ := guardLoginService(t, nil, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, guardSuccessCredentials)
	})
	svc.admin = admin
	job, err := svc.StartCredentialLogin(context.Background(), "user@example.com")
	require.NoError(t, err)
	finished := awaitCredentialLogin(t, svc, job.ID)
	require.Equal(t, AccountTokenGuardJobSucceeded, finished.Status, finished.Error)
	require.NotNil(t, repo.created)
	require.Empty(t, repo.created.GroupIDs)
	require.True(t, repo.created.IsRandomProxy())
	require.Nil(t, repo.created.ProxyID)
	require.True(t, repo.created.AntiDegradationEnabled())
	require.False(t, OpenAICodexTicketAccountEnabled(repo.created))
	require.Equal(t, "user@example.com", repo.created.GetCredential("email"))
}

func TestAccountTokenGuardLoginImportConfigurationFailurePreventsAuthorization(t *testing.T) {
	admin, _ := accountImportDefaultTestService(t, DefaultAccountImportSettings())
	admin.settingService.settingRepo = &accountImportSettingsRepoStub{raw: "invalid-json"}
	svc := &AccountTokenGuardService{admin: admin}
	input, err := svc.credentialLoginCreateInput(context.Background(), "user@example.com")
	require.Error(t, err)
	require.Nil(t, input)
}
