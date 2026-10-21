package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func cpsImportRuntimeSettings() AccountImportSettings {
	settings := DefaultAccountImportSettings()
	settings.Enabled = true
	settings.ProtectionEnabled = false
	settings.CodexTicketEnabled = false
	settings.Extra = map[string]any{
		OpenAICPSEnabledExtraKey:       true,
		OpenAICPSTicketEnabledExtraKey: true,
		OpenAICPSProfileExtraKey:       map[string]any{"mode": "custom", "userAgent": "codex_exec/0.155.0"},
		OpenAICPSTLSStrategyExtraKey:   OpenAICPSTLSStrategyCompat,
	}
	return settings
}

// 实际执行创建和仓储写入成功路径；未注入隐私 client，因此 OAuth 回调不会访问网络。
func cpsImportRuntimeCreate(t *testing.T, svc *adminServiceImpl, repo *importOptionsAccountRepo, input *CreateAccountInput) *Account {
	t.Helper()
	account, err := svc.CreateAccount(context.Background(), input)
	require.NoError(t, err)
	require.NotNil(t, repo.created)
	require.Same(t, repo.created, account)
	return account
}

func TestAccountImportCPSRuntimeStoredDefaultsReachAccountAndTransport(t *testing.T) {
	for _, accountType := range []string{AccountTypeOAuth, AccountTypeSetupToken} {
		t.Run(accountType, func(t *testing.T) {
			svc, repo := accountImportDefaultTestService(t, DefaultAccountImportSettings())
			settings := cpsImportRuntimeSettings()
			saved, err := svc.settingService.UpdateAccountImportSettings(context.Background(), settings)
			require.NoError(t, err)
			reloaded, err := svc.settingService.GetAccountImportSettings(context.Background())
			require.NoError(t, err)
			require.Equal(t, saved, reloaded)
			input := accountImportDefaultTestInput()
			input.Type = accountType
			account := cpsImportRuntimeCreate(t, svc, repo, input)
			require.True(t, account.IsOpenAICPSModeEnabled())
			require.True(t, account.IsOpenAICPSCodexTicketEnabled())
			require.False(t, OpenAICodexTicketAccountEnabled(account), "CPS 借票偏好与账号打票开关独立")
			require.False(t, account.AntiDegradationEnabled())
			for _, transport := range []string{"http", "ws"} {
				require.NotNil(t, resolveOpenAICPSTLSProfile(account, transport))
			}
			profile, err := NewOpenAICPSProfileResolver(nil).Resolve(context.Background(), account)
			require.NoError(t, err)
			require.Equal(t, "codex_exec/0.155.0", profile.UserAgent())
			require.Equal(t, "codex_exec", profile.Originator)
			require.Equal(t, "0.155.0", profile.CodexVersion)
			require.Nil(t, input.Extra, "导入过程不能把默认值回写到请求 map")
			account.Extra[OpenAICPSProfileExtraKey].(map[string]any)["userAgent"] = "changed"
			reloaded, err = svc.settingService.GetAccountImportSettings(context.Background())
			require.NoError(t, err)
			require.Equal(t, saved, reloaded, "账号 Profile 不得共享默认配置的可变对象")
		})
	}
}

func TestAccountImportCPSRuntimeExplicitOverridesRemainIndependent(t *testing.T) {
	for _, mode := range []bool{false, true} {
		t.Run(map[bool]string{false: "disabled", true: "enabled"}[mode], func(t *testing.T) {
			svc, repo := accountImportDefaultTestService(t, cpsImportRuntimeSettings())
			input := accountImportDefaultTestInput()
			input.Extra = map[string]any{
				OpenAICPSEnabledExtraKey:       mode,
				OpenAICPSTicketEnabledExtraKey: false,
				OpenAICPSProfileExtraKey:       map[string]any{"mode": "custom", "userAgent": "codex-tui/0.154.0"},
				OpenAICPSTLSStrategyExtraKey:   OpenAICPSTLSStrategyInherit,
			}
			account := cpsImportRuntimeCreate(t, svc, repo, input)
			require.Equal(t, mode, account.IsOpenAICPSModeEnabled())
			require.False(t, account.IsOpenAICPSCodexTicketEnabled())
			require.Equal(t, false, account.Extra[OpenAICPSTicketEnabledExtraKey])
			require.Equal(t, OpenAICPSTLSStrategyInherit, account.GetExtraString(OpenAICPSTLSStrategyExtraKey))
			require.Nil(t, resolveOpenAICPSTLSProfile(account, "http"))
			require.Nil(t, resolveOpenAICPSTLSProfile(account, "ws"))
			profile, err := NewOpenAICPSProfileResolver(nil).Resolve(context.Background(), account)
			require.NoError(t, err)
			require.Equal(t, "codex-tui/0.154.0", profile.UserAgent())
			require.Equal(t, input.Extra[OpenAICPSProfileExtraKey], account.Extra[OpenAICPSProfileExtraKey])
			require.Len(t, input.Extra, 4)
		})
	}
}

func TestAccountImportCPSRuntimeIneligibleAccountsReceiveNoCPSDefaults(t *testing.T) {
	for _, tc := range []struct {
		name, platform, accountType, authKey, authMode string
	}{
		{"openai_api_key", PlatformOpenAI, AccountTypeAPIKey, "", ""},
		{"anthropic", PlatformAnthropic, AccountTypeOAuth, "", ""},
		{"gemini", PlatformGemini, AccountTypeAPIKey, "", ""},
		{"personal_access_token", PlatformOpenAI, AccountTypeOAuth, openAIAuthModeCredentialKey, OpenAIAuthModePersonalAccessToken},
		{"legacy_personal_access_token", PlatformOpenAI, AccountTypeOAuth, openAIAuthModeLegacyCredentialKey, OpenAIAuthModePersonalAccessToken},
		{"agent_identity", PlatformOpenAI, AccountTypeOAuth, openAIAuthModeCredentialKey, OpenAIAuthModeAgentIdentity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo := accountImportDefaultTestService(t, cpsImportRuntimeSettings())
			input := accountImportDefaultTestInput()
			input.Platform, input.Type = tc.platform, tc.accountType
			if tc.authKey != "" {
				input.Credentials[tc.authKey] = tc.authMode
			}
			account := cpsImportRuntimeCreate(t, svc, repo, input)
			require.False(t, account.IsOpenAICPSModeEnabled())
			require.False(t, account.IsOpenAICPSCodexTicketEnabled())
			for _, key := range append(append([]string{}, accountImportCPSKeys...), accountImportCPSProfileKeys...) {
				require.NotContains(t, account.Extra, key)
			}
			require.Nil(t, resolveOpenAICPSTLSProfile(account, "http"))
		})
	}
}

func TestAccountImportCPSRuntimeKeepsExistingProxySelection(t *testing.T) {
	for _, mode := range []string{"fixed", "random"} {
		t.Run(mode, func(t *testing.T) {
			settings := cpsImportRuntimeSettings()
			settings.ProxyMode = mode
			proxyID := int64(7)
			if mode == "fixed" {
				settings.ProxyID = &proxyID
			} else {
				settings.Extra[RandomProxyPoolScopeExtraKey] = RandomProxyPoolAll
				settings.Extra[RandomProxyEmptyPoolPolicyExtraKey] = RandomProxyEmptyPoolPolicyReject
			}
			svc, repo := accountImportDefaultTestService(t, settings)
			svc.proxyRepo = &accountImportProxyRepoStub{proxy: &Proxy{ID: proxyID, Status: StatusActive}}
			account := cpsImportRuntimeCreate(t, svc, repo, accountImportDefaultTestInput())
			require.True(t, account.IsOpenAICPSModeEnabled())
			if mode == "fixed" {
				require.Equal(t, &proxyID, account.ProxyID)
				require.False(t, account.IsRandomProxy())
			} else {
				require.True(t, account.IsRandomProxy())
				require.Nil(t, account.ProxyID, "随机代理应保持运行时选择，不能变成固定关联")
				require.Equal(t, RandomProxyPoolAll, account.Extra[RandomProxyPoolScopeExtraKey])
				require.Equal(t, RandomProxyEmptyPoolPolicyReject, account.Extra[RandomProxyEmptyPoolPolicyExtraKey])
			}
		})
	}
}

func TestAccountImportCPSRuntimeDisabledDefaultsAndOptOutHaveNoEffect(t *testing.T) {
	for _, optOut := range []bool{false, true} {
		t.Run(map[bool]string{false: "defaults_disabled", true: "import_opt_out"}[optOut], func(t *testing.T) {
			settings := cpsImportRuntimeSettings()
			settings.Enabled = optOut
			svc, repo := accountImportDefaultTestService(t, settings)
			input := accountImportDefaultTestInput()
			input.SkipImportDefaults = optOut
			proxyID := int64(21)
			input.ProxyID = &proxyID
			if optOut {
				svc.settingService.settingRepo = &accountImportSettingsRepoStub{readErr: errors.New("opt out must not read defaults")}
			}
			account := cpsImportRuntimeCreate(t, svc, repo, input)
			require.False(t, account.IsOpenAICPSModeEnabled())
			require.False(t, account.IsOpenAICPSCodexTicketEnabled())
			require.Equal(t, &proxyID, account.ProxyID)
			for _, key := range append(append([]string{}, accountImportCPSKeys...), accountImportCPSProfileKeys...) {
				require.NotContains(t, account.Extra, key)
			}
			require.Nil(t, resolveOpenAICPSTLSProfile(account, "http"))
		})
	}
}
