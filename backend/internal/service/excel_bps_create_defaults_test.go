//go:build unit

package service

import (
	"context"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func excelBPSImportSettings() AccountImportSettings {
	settings := DefaultAccountImportSettings()
	settings.Enabled, settings.ExcelBPSEnabled = true, true
	settings.Extra = map[string]any{CodexTicketProxyModeExtraKey: "account"}
	return settings
}

func TestAccountImportDefaultsExcelBPSOnlyForEligibleOAuthAndSkipsTicketDefaults(t *testing.T) {
	svc, _ := accountImportDefaultTestService(t, excelBPSImportSettings())
	input := accountImportDefaultTestInput()
	input.Type = AccountTypeOAuth
	account, err := svc.CreateAccount(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, true, account.Extra[excelBPSExtraKey], "导入默认 BPS 配置应保存")
	require.Equal(t, true, account.Extra[ExcelBPSAuthorizationPendingKey])
	require.False(t, account.IsExcelBPSEnabled(), "Codex 主授权等待独立 Excel 授权")
	require.NotContains(t, account.Extra, OpenAICodexTicketEnabledExtraKey)
	require.NotContains(t, account.Extra, CodexTicketProxyModeExtraKey)
	require.True(t, isOpenAICodexTicketAccount(account), "待授权时保留原生票据路由")
	require.Nil(t, input.Extra, "默认值不能写回调用方输入")

	for name, mutate := range map[string]func(*CreateAccountInput){
		"setup-token": func(in *CreateAccountInput) {},
		"apikey":      func(in *CreateAccountInput) { in.Type = AccountTypeAPIKey },
		"anthropic":   func(in *CreateAccountInput) { in.Platform, in.Type = PlatformAnthropic, AccountTypeOAuth },
		"pat": func(in *CreateAccountInput) {
			in.Type = AccountTypeOAuth
			in.Credentials = map[string]any{"access_token": "test-token", "auth_mode": "personal_access_token"}
		},
		"agent-identity": func(in *CreateAccountInput) {
			in.Type = AccountTypeOAuth
			in.Credentials = map[string]any{"access_token": "test-token", "auth_mode": OpenAIAuthModeAgentIdentity}
		},
		"free": func(in *CreateAccountInput) {
			in.Type = AccountTypeOAuth
			in.Credentials = map[string]any{"access_token": "test-token", "plan_type": " Free "}
		},
	} {
		t.Run(name, func(t *testing.T) {
			svc, _ := accountImportDefaultTestService(t, excelBPSImportSettings())
			input := accountImportDefaultTestInput()
			mutate(input)
			account, err := svc.CreateAccount(context.Background(), input)
			require.NoError(t, err)
			require.NotContains(t, account.Extra, excelBPSExtraKey)
		})
	}
}

func TestAccountImportDefaultsFreeOAuthPreservesExplicitBPSFalse(t *testing.T) {
	svc, _ := accountImportDefaultTestService(t, excelBPSImportSettings())
	input := accountImportDefaultTestInput()
	input.Type = AccountTypeOAuth
	input.Credentials["plan_type"] = "free"
	input.Extra = map[string]any{excelBPSExtraKey: false}

	account, err := svc.CreateAccount(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, false, account.Extra[excelBPSExtraKey])
	require.False(t, account.IsExcelBPSEnabled())
	require.Equal(t, false, input.Extra[excelBPSExtraKey])
}

func TestAccountImportDefaultsExcelBPSKeepsExplicitValueAndDisabledSetting(t *testing.T) {
	svc, _ := accountImportDefaultTestService(t, excelBPSImportSettings())
	input := accountImportDefaultTestInput()
	input.Type, input.Extra = AccountTypeOAuth, map[string]any{excelBPSExtraKey: false}
	account, err := svc.CreateAccount(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, false, account.Extra[excelBPSExtraKey])
	require.True(t, isOpenAICodexTicketAccount(account))
	require.Equal(t, "account", account.Extra[CodexTicketProxyModeExtraKey])

	settings := excelBPSImportSettings()
	settings.ExcelBPSEnabled = false
	svc, _ = accountImportDefaultTestService(t, settings)
	input = accountImportDefaultTestInput()
	input.Type = AccountTypeOAuth
	account, err = svc.CreateAccount(context.Background(), input)
	require.NoError(t, err)
	require.NotContains(t, account.Extra, excelBPSExtraKey)
	require.True(t, OpenAICodexTicketAccountEnabled(account))
}

func TestAccountImportSettingsExcelBPSRoundTrip(t *testing.T) {
	ctx := context.Background()
	repo := &accountImportSettingsRepoStub{}
	svc := &SettingService{settingRepo: repo}
	settings, err := svc.GetAccountImportSettings(ctx)
	require.NoError(t, err)
	require.False(t, settings.ExcelBPSEnabled)
	settings.ExcelBPSEnabled = true
	settings.ExcelBPSOptions.IgnoreEncryptedContent = true
	settings.ExcelBPSOptions.OmitUnsupportedTools = true
	_, err = svc.UpdateAccountImportSettings(ctx, *settings)
	require.NoError(t, err)
	reread, err := svc.GetAccountImportSettings(ctx)
	require.NoError(t, err)
	require.True(t, reread.ExcelBPSEnabled)
	require.True(t, reread.ExcelBPSOptions.IgnoreEncryptedContent)
	require.True(t, reread.ExcelBPSOptions.OmitUnsupportedTools)
	require.Contains(t, repo.raw, `"ignore_encrypted_content":true`)
	require.Contains(t, repo.raw, `"omit_unsupported_tools":true`)

	legacy := &accountImportSettingsRepoStub{raw: `{"enabled":true,"protection_enabled":true,"codex_ticket_enabled":true,"proxy_mode":"preserve","proxy_id":null,"extra":{}}`}
	old, err := (&SettingService{settingRepo: legacy}).GetAccountImportSettings(ctx)
	require.NoError(t, err, "旧配置缺少 excel_bps_enabled 时应按关闭读取")
	require.False(t, old.ExcelBPSEnabled)
	require.False(t, old.ExcelBPSOptions.IgnoreEncryptedContent)
	require.False(t, old.ExcelBPSOptions.OmitUnsupportedTools)
}

func TestSharedPoolCreateExcelBPSSetsFlagAndRejectsIneligible(t *testing.T) {
	enabled, disabled := true, false
	for _, ticket := range []*bool{nil, &enabled, &disabled} {
		in := SharedPoolAccountInput{Name: "mine", Platform: PlatformOpenAI, Type: AccountTypeOAuth, Concurrency: 3,
			Credentials: map[string]any{"access_token": "test-token", "plan_type": "pro"}, ExcelBPSEnabled: &enabled, CodexTicketEnabled: ticket}
		accounts := &sharedTicketAccounts{}
		s := &SharedPoolService{repo: &sharedTicketCreateRepo{accounts: accounts}, accounts: accounts, earnings: sharedPoolTotalsStub{}}
		view, err := s.Create(context.Background(), 7, in)
		require.NoError(t, err)
		require.False(t, accounts.account.IsExcelBPSEnabled(), "缺独立授权时不能将 Codex 主凭据发给 Excel")
		require.Equal(t, true, accounts.account.Extra[ExcelBPSAuthorizationPendingKey])
		if ticket == nil {
			require.NotContains(t, accounts.account.Extra, OpenAICodexTicketEnabledExtraKey)
		} else {
			require.Equal(t, *ticket, accounts.account.Extra[OpenAICodexTicketEnabledExtraKey])
		}
		require.NotNil(t, view.ExcelBPSEnabled)
		require.True(t, *view.ExcelBPSEnabled, "保留用户请求的开关，实际路由等待授权")
	}

	in := SharedPoolAccountInput{Name: "mine", Platform: PlatformOpenAI, Type: AccountTypeOAuth, Concurrency: 3,
		Credentials: map[string]any{"access_token": "test-token"}, ExcelBPSEnabled: &disabled}
	accounts := &sharedTicketAccounts{}
	s := &SharedPoolService{repo: &sharedTicketCreateRepo{accounts: accounts}, accounts: accounts, earnings: sharedPoolTotalsStub{}}
	_, err := s.Create(context.Background(), 7, in)
	require.NoError(t, err)
	require.NotContains(t, accounts.account.Extra, excelBPSExtraKey)

	for _, account := range []SharedPoolAccountInput{
		{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "sk-test"}},
		{Platform: PlatformAnthropic, Type: AccountTypeOAuth, Credentials: map[string]any{"access_token": "test-token"}},
	} {
		account.Name, account.Concurrency, account.ExcelBPSEnabled = "mine", 3, &enabled
		s := &SharedPoolService{repo: &sharedPoolRepoStub{}}
		_, err := s.Create(context.Background(), 7, account)
		require.Equal(t, "EXCEL_BPS_UNSUPPORTED_ACCOUNT", infraerrors.Reason(err))
	}
}

type sharedBPSTicketTransitionRepo struct {
	*sharedTicketCreateRepo
}

func (r *sharedBPSTicketTransitionRepo) UpdateSharedAccount(_ context.Context, _, _ int64, input SharedPoolAccountUpdate) error {
	if input.ExcelBPSChanged {
		replaceExcelBPSExtra(r.accounts.account.Extra, input.ExcelBPSExtra)
	}
	return nil
}

func TestSharedPoolBPSChangesPreserveStoredTicketChoice(t *testing.T) {
	for _, ticketEnabled := range []bool{false, true} {
		for _, scoped := range []bool{false, true} {
			accounts := &sharedTicketAccounts{}
			repo := &sharedBPSTicketTransitionRepo{sharedTicketCreateRepo: &sharedTicketCreateRepo{accounts: accounts}}
			svc := &SharedPoolService{repo: repo, accounts: accounts, earnings: sharedPoolTotalsStub{}}
			input := SharedPoolAccountInput{Name: "mine", Platform: PlatformOpenAI, Type: AccountTypeOAuth, Concurrency: 3,
				Credentials:     map[string]any{"access_token": "test-token", "plan_type": "pro"},
				ExcelBPSEnabled: new(true), CodexTicketEnabled: new(ticketEnabled)}
			_, err := svc.Create(context.Background(), 7, input)
			require.NoError(t, err)
			require.Equal(t, ticketEnabled, accounts.account.Extra[OpenAICodexTicketEnabledExtraKey])
			require.Equal(t, ticketEnabled, OpenAICodexTicketAccountEnabled(accounts.account), "待独立授权不阻断原生票据策略")
			input.Credentials, input.CodexTicketEnabled = nil, nil
			input.ExcelBPSEnabled = new(scoped)
			if scoped {
				models := []string{"gpt-6-astra"}
				input.ExcelBPSOptions = &ExcelBPSOptions{Models: &models}
			}
			view, err := svc.Update(context.Background(), 7, accounts.account.ID, input)
			require.NoError(t, err)
			require.Equal(t, ticketEnabled, accounts.account.Extra[OpenAICodexTicketEnabledExtraKey])
			require.Equal(t, ticketEnabled, OpenAICodexTicketAccountEnabled(accounts.account))
			require.Equal(t, new(ticketEnabled), view.CodexTicketEnabled)
		}
	}
}

func TestSharedPoolUpdateExcelBPSReplacesOptionFamily(t *testing.T) {
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{
		SharedPoolOwnerKey: int64(7), excelBPSExtraKey: true, excelBPSModelsExtraKey: []any{"gpt-5"},
		excelBPSAutoDisableOn403ExtraKey: true, "keep": "me",
	}}
	s, _ := newSharedTicketService(account)
	repo := s.repo.(*sharedPoolRepoStub)
	enabled, disabled := true, false
	models := []string{" gpt-6-astra ", "gpt-6-astra"}
	in := SharedPoolAccountInput{Name: "mine", Platform: PlatformOpenAI, Type: AccountTypeOAuth, Concurrency: 2,
		ExcelBPSEnabled: &enabled, ExcelBPSOptions: &ExcelBPSOptions{Models: &models, CacheCreationAsInput: true}}
	_, err := s.Update(context.Background(), 7, 1, in)
	require.NoError(t, err)
	require.True(t, repo.lastUpdate.ExcelBPSChanged)
	require.Equal(t, map[string]any{excelBPSExtraKey: true, excelBPSModelsExtraKey: []string{"gpt-6-astra"},
		excelBPSCacheCreationAsInputExtraKey: true, ExcelBPSAuthorizationPendingKey: true}, repo.lastUpdate.ExcelBPSExtra)
	require.Equal(t, "me", account.Extra["keep"], "更新计算不能改写读取到的账号")

	in.ExcelBPSEnabled, in.ExcelBPSOptions = &disabled, nil
	_, err = s.Update(context.Background(), 7, 1, in)
	require.NoError(t, err)
	require.True(t, repo.lastUpdate.ExcelBPSChanged)
	require.Equal(t, map[string]any{ExcelBPSAuthorizationPendingKey: false}, repo.lastUpdate.ExcelBPSExtra)

	in.ExcelBPSEnabled = nil
	_, err = s.Update(context.Background(), 7, 1, in)
	require.NoError(t, err)
	require.False(t, repo.lastUpdate.ExcelBPSChanged, "未传 BPS 字段时不能覆盖已有配置")

	in.ExcelBPSEnabled, in.ExcelBPSOptions = &disabled, &ExcelBPSOptions{AutoDisableOn403: true}
	_, err = s.Update(context.Background(), 7, 1, in)
	require.Equal(t, "EXCEL_BPS_OPTIONS_REQUIRE_ENABLED", infraerrors.Reason(err))
}

func TestSharedPoolCreateExcelBPSOptionsKeepTicketForScopedModels(t *testing.T) {
	enabled := true
	models := []string{"gpt-6-astra"}
	in := SharedPoolAccountInput{Name: "mine", Platform: PlatformOpenAI, Type: AccountTypeOAuth, Concurrency: 3,
		Credentials: map[string]any{"access_token": "test-token", "plan_type": "pro"}, ExcelBPSEnabled: &enabled,
		ExcelBPSOptions: &ExcelBPSOptions{Models: &models, AutoDisableOn403: true, IgnoreEncryptedContent: true, OmitUnsupportedTools: true}}
	accounts := &sharedTicketAccounts{}
	s := &SharedPoolService{repo: &sharedTicketCreateRepo{accounts: accounts}, accounts: accounts, earnings: sharedPoolTotalsStub{}}
	view, err := s.Create(context.Background(), 7, in)
	require.NoError(t, err)
	extra := accounts.account.Extra
	require.Equal(t, true, extra[excelBPSExtraKey])
	require.Equal(t, []string{"gpt-6-astra"}, extra[excelBPSModelsExtraKey])
	require.Equal(t, true, extra[excelBPSAutoDisableOn403ExtraKey])
	require.False(t, accounts.account.IsExcelBPSEnabled())
	require.Equal(t, true, extra[ExcelBPSIgnoreEncryptedContentKey])
	require.Equal(t, true, extra[ExcelBPSOmitUnsupportedToolsKey])
	require.NotContains(t, extra, excelBPSCacheCreationAsInputExtraKey)
	require.True(t, isOpenAICodexTicketAccount(accounts.account), "仅部分模型走 BPS 时其他模型仍可打票")
	require.NotNil(t, view.ExcelBPSOptions)
	require.Equal(t, []string{"gpt-6-astra"}, *view.ExcelBPSOptions.Models)
	require.True(t, view.ExcelBPSOptions.AutoDisableOn403)
	require.True(t, view.ExcelBPSOptions.IgnoreEncryptedContent)
	require.True(t, view.ExcelBPSOptions.OmitUnsupportedTools)
	require.NotNil(t, view.ExcelBPSEnabled)
	require.True(t, *view.ExcelBPSEnabled)
}

func TestSharedPoolBPSRejectsAdminGroupMove(t *testing.T) {
	target := int64(0)
	account := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"plan_type": "pro"}}
	for _, options := range []ExcelBPSOptions{
		{AutoMoveOn403: true, TargetGroupID: &target},
		{AutoMoveOn403: true},
	} {
		_, err := sharedExcelBPSExtra(SharedPoolAccountInput{ExcelBPSEnabled: new(true), ExcelBPSOptions: &options}, account)
		require.Error(t, err)
	}
}

func TestNormalizeExcelBPSOptionsGroupTarget(t *testing.T) {
	zero := int64(0)
	normalized, err := normalizeExcelBPSOptions(ExcelBPSOptions{AutoMoveOn403: true, TargetGroupID: &zero})
	require.NoError(t, err)
	require.Equal(t, &zero, normalized.TargetGroupID)

	_, err = normalizeExcelBPSOptions(ExcelBPSOptions{AutoMoveOn403: true})
	require.Equal(t, "OPENAI_EXCEL_BPS_INVALID", infraerrors.Reason(err))

	negative := int64(-1)
	_, err = normalizeExcelBPSOptions(ExcelBPSOptions{AutoMoveOn403: true, TargetGroupID: &negative})
	require.Equal(t, "OPENAI_EXCEL_BPS_INVALID", infraerrors.Reason(err))

	normalized, err = normalizeExcelBPSOptions(ExcelBPSOptions{TargetGroupID: &zero})
	require.NoError(t, err)
	require.Nil(t, normalized.TargetGroupID)
}

func TestAccountImportDefaultsExcelBPSOptions(t *testing.T) {
	settings := excelBPSImportSettings()
	models := []string{"gpt-6-astra"}
	settings.ExcelBPSOptions = ExcelBPSOptions{Models: &models, AutoDisableOn403: true, CacheCreationAsInput: true, IgnoreEncryptedContent: true, OmitUnsupportedTools: true}
	svc, _ := accountImportDefaultTestService(t, settings)
	input := accountImportDefaultTestInput()
	input.Type = AccountTypeOAuth
	account, err := svc.CreateAccount(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, true, account.Extra[excelBPSExtraKey])
	require.Equal(t, true, account.Extra[ExcelBPSAuthorizationPendingKey])
	require.False(t, account.IsExcelBPSEnabled())
	require.Equal(t, []string{"gpt-6-astra"}, account.Extra[excelBPSModelsExtraKey])
	require.Equal(t, &settings.ExcelBPSOptions, ExcelBPSOptionsFromAccount(account), "保存全部子选项供授权完成后使用")
	require.False(t, account.IsExcelBPSAutoDisableOn403Enabled())
	require.False(t, account.IsExcelBPSCacheCreationAsInputEnabled())
	require.False(t, account.IsExcelBPSIgnoreEncryptedContentEnabled())
	require.False(t, account.IsExcelBPSOmitUnsupportedToolsEnabled())
	require.True(t, isOpenAICodexTicketAccount(account), "限定模型时其他模型保留打票")

	// 导入文件显式写了任何 BPS 字段时，整组以文件为准。
	svc, _ = accountImportDefaultTestService(t, settings)
	input = accountImportDefaultTestInput()
	input.Type, input.Extra = AccountTypeOAuth, map[string]any{excelBPSAutoDisableOn403ExtraKey: false}
	account, err = svc.CreateAccount(context.Background(), input)
	require.NoError(t, err)
	require.NotContains(t, account.Extra, excelBPSExtraKey)
	require.NotContains(t, account.Extra, excelBPSModelsExtraKey)
	require.NotContains(t, account.Extra, excelBPSCacheCreationAsInputExtraKey)
	require.NotContains(t, account.Extra, ExcelBPSIgnoreEncryptedContentKey)
	require.NotContains(t, account.Extra, ExcelBPSOmitUnsupportedToolsKey)
}

func TestAccountImportSettingsExcelBPSOptionsNormalize(t *testing.T) {
	ctx := context.Background()
	svc := &SettingService{settingRepo: &accountImportSettingsRepoStub{}}
	settings, err := svc.GetAccountImportSettings(ctx)
	require.NoError(t, err)
	require.Nil(t, settings.ExcelBPSOptions.Models, "默认对所有模型启用")
	models := []string{" gpt-6-astra ", "", "gpt-6-astra", "gpt-5"}
	settings.ExcelBPSEnabled = true
	settings.ExcelBPSOptions = ExcelBPSOptions{Models: &models, CacheCreationAsInput: true}
	_, err = svc.UpdateAccountImportSettings(ctx, *settings)
	require.NoError(t, err)
	reread, err := svc.GetAccountImportSettings(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"gpt-6-astra", "gpt-5"}, *reread.ExcelBPSOptions.Models)
	require.True(t, reread.ExcelBPSOptions.CacheCreationAsInput)
	require.False(t, reread.ExcelBPSOptions.AutoDisableOn403)

	tooMany := make([]string, maxExcelBPSModels+1)
	for i := range tooMany {
		tooMany[i] = "model-" + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	settings.ExcelBPSOptions.Models = &tooMany
	_, err = svc.UpdateAccountImportSettings(ctx, *settings)
	require.Equal(t, "EXCEL_BPS_MODELS_INVALID", infraerrors.Reason(err))
}
