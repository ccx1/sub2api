package service

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCPSHostingLifecycleAndReadOnlyReadiness(t *testing.T) {
	service, repo, remote := newCPSHostingFixture(t)
	ctx := context.Background()
	require.NoError(t, service.TestCPSHostingConnection(ctx, repo.connection))
	require.NoError(t, processCPSHostingFixture(ctx, service, repo))
	require.True(t, repo.completed)
	require.Equal(t, "ready", repo.binding.ObservedState)
	require.NotEmpty(t, repo.binding.ProviderState["remote_account_id"])
	require.NotEmpty(t, repo.binding.ProviderState["remote_group_id"])
	require.NotContains(t, repo.account.Credentials, "access_token")
	require.NotContains(t, repo.account.Credentials, "refresh_token")
	require.True(t, remote.account.Enabled)
	require.True(t, remote.key.Enabled)
	resolved, err := service.ResolveAccount(ctx, repo.account)
	require.NoError(t, err)
	require.Equal(t, remote.plain, resolved.APIKey)
	require.Equal(t, repo.connection.BaseURL, resolved.BaseURL)
	require.Equal(t, repo.binding.VMID, resolved.VMID)
	remote.calls = nil
	require.NoError(t, processCPSHostingFixture(ctx, service, repo))
	for _, call := range remote.calls {
		require.True(t, strings.HasPrefix(call, "GET "), call)
	}
	require.Equal(t, 1, remote.imports)
	repo.account.Schedulable = false
	repo.binding.DesiredState = "stopped"
	repo.binding.Generation++
	require.NoError(t, processCPSHostingFixture(ctx, service, repo))
	require.Equal(t, "stopped", repo.binding.ObservedState)
	require.False(t, remote.account.Enabled)
	require.False(t, remote.key.Enabled)
	_, err = service.ResolveAccount(ctx, repo.account)
	require.Error(t, err)
	repo.account.Schedulable = true
	repo.binding.DesiredState = "ready"
	repo.binding.Generation++
	require.NoError(t, processCPSHostingFixture(ctx, service, repo))
	require.Equal(t, 1, remote.imports, "恢复不得重推远端已轮换的凭据")
	repo.deleted = true
	repo.binding.DesiredState = "deleted"
	repo.binding.Generation++
	require.NoError(t, processCPSHostingFixture(ctx, service, repo))
	require.Equal(t, "deleted", repo.binding.ObservedState)
	require.Nil(t, remote.key)
	require.Nil(t, remote.account)
	require.Nil(t, remote.group)
	require.NoError(t, processCPSHostingFixture(ctx, service, repo), "清理重试应幂等")
}

func TestCPSHostingRecoversLostMutationReplies(t *testing.T) {
	for _, stage := range []string{"group", "import", "key"} {
		t.Run(stage, func(t *testing.T) {
			service, repo, remote := newCPSHostingFixture(t)
			remote.lostGroup, remote.lostImport, remote.lostKey = stage == "group", stage == "import", stage == "key"
			require.Error(t, processCPSHostingFixture(context.Background(), service, repo))
			require.Contains(t, repo.account.Credentials, "access_token", "确认前不得清除本地交接凭据")
			require.NoError(t, processCPSHostingFixture(context.Background(), service, repo))
			require.Equal(t, 1, remote.imports, "不确定导入不能重复推送 RT")
			require.True(t, repo.completed)
			require.Equal(t, "ready", repo.binding.ObservedState)
		})
	}
}

func TestCPSHostingUnknownImportDoesNotReplayOrLoseCleanup(t *testing.T) {
	service, repo, remote := newCPSHostingFixture(t)
	remote.unknownImport = true
	require.Error(t, processCPSHostingFixture(context.Background(), service, repo))
	require.ErrorContains(t, processCPSHostingFixture(context.Background(), service, repo), "禁止重复推送令牌")
	require.Equal(t, 1, remote.imports)
	require.Contains(t, repo.account.Credentials, "refresh_token")
	repo.deleted = true
	repo.binding.DesiredState = "deleted"
	repo.binding.Generation++
	require.ErrorContains(t, processCPSHostingFixture(context.Background(), service, repo), "保留清理任务")
	require.NotEqual(t, "deleted", repo.binding.ObservedState)
	require.Equal(t, 1, remote.imports)
}

func TestCPSHostingUnconfirmedExistingCredentialUpdateKeepsNewLocalToken(t *testing.T) {
	service, repo, remote := newCPSHostingFixture(t)
	require.NoError(t, processCPSHostingFixture(context.Background(), service, repo))
	repo.completed = false
	remote.expectAccess = cpsHostingTestAccessToken("renewed")
	repo.account.Credentials["access_token"] = remote.expectAccess
	repo.account.Credentials["refresh_token"] = "refresh-cps-test"
	remote.unknownImport = true
	require.Error(t, processCPSHostingFixture(context.Background(), service, repo))
	require.Equal(t, "true", repo.binding.ProviderState["import_existing"])
	require.ErrorContains(t, processCPSHostingFixture(context.Background(), service, repo), "导入结果尚未确认")
	require.False(t, repo.completed)
	require.Equal(t, remote.expectAccess, repo.account.Credentials["access_token"])
	require.NotEqual(t, repo.binding.CredentialDigest, repo.binding.ImportedDigest)
	require.Equal(t, 2, remote.imports, "未知的既有账号更新也不能重复推送新 RT")
	require.False(t, remote.key.Enabled)
}

func TestCPSHostingCleanupRecoversLostKeyCreationReply(t *testing.T) {
	service, repo, remote := newCPSHostingFixture(t)
	remote.lostKey = true
	require.Error(t, processCPSHostingFixture(context.Background(), service, repo))
	require.Empty(t, repo.binding.KeyID)
	require.NotNil(t, remote.key)
	repo.deleted = true
	repo.binding.DesiredState = "deleted"
	repo.binding.Generation++
	require.NoError(t, processCPSHostingFixture(context.Background(), service, repo))
	require.Equal(t, "deleted", repo.binding.ObservedState)
	require.Nil(t, remote.key)
	require.Nil(t, remote.account)
	require.Nil(t, remote.group)
}

func TestCPSHostingRejectsUnownedDuplicateBeforeImport(t *testing.T) {
	service, repo, remote := newCPSHostingFixture(t)
	remote.account = &cpsHostingAccount{ID: "acct_existing", Name: "another-owner", Provider: PlatformOpenAI,
		AuthenticationKind: "oauth", UserID: "upstream-user", AccountID: "upstream-workspace", Enabled: true}
	require.ErrorContains(t, processCPSHostingFixture(context.Background(), service, repo), "禁止覆盖未绑定账号")
	require.Zero(t, remote.imports)
	require.Equal(t, "another-owner", remote.account.Name)
	require.True(t, remote.account.Enabled)
	require.Contains(t, repo.account.Credentials, "access_token")
}

func TestCPSHostingRejectsScopeAndIdentityChanges(t *testing.T) {
	for _, change := range []string{"all_key", "extra_group", "foreign_member", "wrong_account", "wrong_secret", "wrong_owner"} {
		t.Run(change, func(t *testing.T) {
			service, repo, remote := newCPSHostingFixture(t)
			require.NoError(t, processCPSHostingFixture(context.Background(), service, repo))
			switch change {
			case "all_key":
				remote.key.RoutingScope, remote.key.Groups = "all", nil
			case "extra_group":
				remote.key.Groups = append(remote.key.Groups, cpsHostingGroup{ID: "grp_other", Enabled: true})
			case "foreign_member":
				remote.foreignMember = true
			case "wrong_account":
				remote.account.UserID = "another-user"
			case "wrong_secret":
				remote.plain = "unrelated-secret"
			case "wrong_owner":
				remote.group.Description = "another-owner"
			}
			remote.calls = nil
			_, err := service.ResolveAccount(context.Background(), repo.account)
			require.Error(t, err)
			for _, call := range remote.calls {
				require.True(t, strings.HasPrefix(call, "GET "), call)
			}
		})
	}
}

func TestCPSHostingResolveRejectsLateLocalStateChanges(t *testing.T) {
	for _, change := range []string{"disabled", "rebound", "generation", "deleted"} {
		t.Run(change, func(t *testing.T) {
			service, repo, remote := newCPSHostingFixture(t)
			require.NoError(t, processCPSHostingFixture(context.Background(), service, repo))
			remote.beforeDetail = func() {
				remote.beforeDetail = nil
				switch change {
				case "disabled":
					repo.account.Schedulable = false
				case "rebound":
					repo.account.Extra["vm2api_connection_id"] = "another-connection"
				case "generation":
					repo.binding.Generation++
				case "deleted":
					repo.deleted = true
				}
			}
			resolved, err := service.ResolveAccount(context.Background(), repo.account)
			require.Error(t, err)
			require.Nil(t, resolved)
		})
	}
}

func TestCPSHostingLateImportCannotCompleteNewGeneration(t *testing.T) {
	service, repo, remote := newCPSHostingFixture(t)
	remote.beforeImport = func() { repo.binding.Generation++ }
	require.ErrorIs(t, processCPSHostingFixture(context.Background(), service, repo), ErrVM2APIChanged)
	require.False(t, repo.completed)
	require.Contains(t, repo.account.Credentials, "access_token")
	require.False(t, remote.account.Enabled)
	require.Nil(t, remote.key)
}

func TestCPSHostingPreservesReadyOnReadOnlyRateLimit(t *testing.T) {
	service, repo, remote := newCPSHostingFixture(t)
	require.NoError(t, processCPSHostingFixture(context.Background(), service, repo))
	work := vm2apiHandoffWork(repo)
	remote.status = http.StatusTooManyRequests
	err := service.processCPSHostingWork(context.Background(), work, repo.account, repo.connection)
	require.Error(t, err)
	require.False(t, work.ReadinessLost)
	require.False(t, work.MutationStarted)
	_, result := vm2apiWorkResult(work, err, time.Now())
	require.True(t, VM2APIDecodeSyncError(result).PreserveReady)
	before := len(remote.calls)
	require.Error(t, service.TestCPSHostingConnection(context.Background(), repo.connection))
	require.Len(t, remote.calls, before, "共享冷却内不得再次请求管理接口")
}
