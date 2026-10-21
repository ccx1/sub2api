package service

import (
	"context"
	"maps"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAICPSTLSStrategyValidatesPreferencesWithoutPreventingCPSDisable(t *testing.T) {
	account := &Account{Platform: "openai", Type: "oauth", Extra: map[string]any{OpenAICPSEnabledExtraKey: true}}
	for _, value := range []any{nil, "", "inherit", "compat"} {
		account.Extra[OpenAICPSTLSStrategyExtraKey] = value
		require.NoError(t, ValidateOpenAICPSTLSStrategy(account))
	}
	for _, value := range []any{true, 12, "other"} {
		account.Extra[OpenAICPSTLSStrategyExtraKey] = value
		require.Error(t, ValidateOpenAICPSTLSStrategy(account))
	}
	account.Extra[OpenAICPSTLSStrategyExtraKey] = "compat"
	account.Extra[OpenAICPSEnabledExtraKey] = false
	require.NoError(t, ValidateOpenAICPSTLSStrategy(account))
	account.Extra[OpenAICPSEnabledExtraKey] = true
	account.Credentials = map[string]any{"auth_mode": OpenAIAuthModeAgentIdentity}
	require.NoError(t, ValidateOpenAICPSTLSStrategy(account))
	require.Nil(t, resolveOpenAICPSTLSProfile(account, "ws"))
}

func TestOpenAICPSTLSResolverDefaultsToCompatUnlessInherit(t *testing.T) {
	account := &Account{Platform: "openai", Type: "oauth", Extra: map[string]any{OpenAICPSEnabledExtraKey: true}}
	require.Nil(t, resolveOpenAICPSTLSProfile(nil, "http"))
	// CPS 开启、未设策略：默认启用握手兼容画像。
	httpProfile := resolveOpenAICPSTLSProfile(account, "http")
	wsProfile := resolveOpenAICPSTLSProfile(account, "ws")
	require.NotNil(t, httpProfile)
	require.NotNil(t, wsProfile)
	require.NotEqual(t, httpProfile.CacheKey(), wsProfile.CacheKey())
	require.Nil(t, resolveOpenAICPSTLSProfile(account, "other"))
	// 显式 compat 与默认一致。
	account.Extra[OpenAICPSTLSStrategyExtraKey] = "compat"
	require.NotNil(t, resolveOpenAICPSTLSProfile(account, "http"))
	// 只有显式 inherit 才回退到全局/标准 TLS。
	account.Extra[OpenAICPSTLSStrategyExtraKey] = "inherit"
	require.Nil(t, resolveOpenAICPSTLSProfile(account, "http"))
	require.Nil(t, resolveOpenAICPSTLSProfile(account, "ws"))
	// 关闭 CPS 后不叠加兼容画像，无论策略取值。
	account.Extra[OpenAICPSTLSStrategyExtraKey] = "compat"
	account.Extra[OpenAICPSEnabledExtraKey] = false
	require.Nil(t, resolveOpenAICPSTLSProfile(account, "http"))
}

func TestCPSCompatibilityTLSIsAnOverlayProtectionChoice(t *testing.T) {
	account := &Account{ID: 9, Platform: PlatformOpenAI, Type: AccountTypeOAuth,
		Concurrency: 7, Extra: map[string]any{OpenAICPSEnabledExtraKey: true,
			codexFingerprintModeExtraKey: string(codexFingerprintDevice),
			"tls_fingerprint_builtin":    "nodejs24", "enable_tls_fingerprint": true}}
	// 默认启用：开 CPS 且未显式 inherit 即视为兼容策略生效。
	preview := PreviewAntiDegradeMode(account, AntiDegradeModeTLSCPS)
	require.True(t, preview.Enabled)
	require.False(t, preview.Eligible)
	require.Equal(t, "cps_compat", preview.TLSProfile)
	// 显式 inherit 覆盖后不再生效，可一键清除 inherit 恢复默认。
	account.Extra[OpenAICPSTLSStrategyExtraKey] = OpenAICPSTLSStrategyInherit
	preview = PreviewAntiDegradeMode(account, AntiDegradeModeTLSCPS)
	require.True(t, preview.Eligible)
	require.False(t, preview.Enabled)
	require.NotEmpty(t, preview.Changes)
	account.Extra[OpenAICPSTLSStrategyExtraKey] = OpenAICPSTLSStrategyCompat
	preview = PreviewAntiDegradeMode(account, AntiDegradeModeTLSCPS)
	require.True(t, preview.Enabled)
	require.False(t, preview.Eligible)
	require.Equal(t, "disabled", account.ProtectionMode())
	require.Equal(t, codexFingerprintDevice, account.GetCodexFingerprintMode())
	require.Equal(t, "nodejs24", account.Extra["tls_fingerprint_builtin"])
}

func TestCPSCompatibilityTLSApplyPreservesBaseProtectionAndRevert(t *testing.T) {
	store := newProtectionSettingsAccountStore()
	store.account.Extra[OpenAICPSEnabledExtraKey] = true
	svc := NewAntiDegradeService(store)
	account, err := svc.ApplyAntiDegradeMode(context.Background(), 1, AntiDegradeMode2)
	require.NoError(t, err)
	marker := maps.Clone(mode1Marker(account))
	identity, _ := codexFingerprintSeed(account.Extra)
	concurrency := account.Concurrency
	account, err = svc.ApplyAntiDegradeMode(context.Background(), 1, AntiDegradeModeTLSCPS)
	require.NoError(t, err)
	require.Equal(t, marker, mode1Marker(account))
	require.Equal(t, string(AntiDegradeMode2), account.ProtectionMode())
	require.Equal(t, concurrency, account.Concurrency)
	require.Equal(t, "nodejs22", account.Extra["tls_fingerprint_builtin"])
	actualIdentity, _ := codexFingerprintSeed(account.Extra)
	require.Equal(t, identity, actualIdentity)
	require.Equal(t, OpenAICPSTLSStrategyCompat, account.Extra[OpenAICPSTLSStrategyExtraKey])
	require.NoError(t, ValidateAccountProtectionConfiguration(account))
	account.Extra[OpenAICPSEnabledExtraKey] = false
	require.NoError(t, ValidateAccountProtectionConfiguration(account))
	require.Nil(t, resolveOpenAICPSTLSProfile(account, "http"))
	account, err = svc.RevertAntiDegrade(context.Background(), 1)
	require.NoError(t, err)
	require.Equal(t, OpenAICPSTLSStrategyCompat, account.Extra[OpenAICPSTLSStrategyExtraKey])
}

func TestCPSCompatibilityTLSChoiceRejectsNormalAndSpecialAccounts(t *testing.T) {
	for _, account := range []*Account{
		{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{}},
		{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{OpenAICPSEnabledExtraKey: true}, Credentials: map[string]any{"auth_mode": OpenAIAuthModeAgentIdentity}},
		{Platform: PlatformAnthropic, Type: AccountTypeOAuth, Extra: map[string]any{OpenAICPSEnabledExtraKey: true}},
	} {
		require.NotEmpty(t, antiDegradeEligibilityIssue(account, AntiDegradeModeTLSCPS))
		require.False(t, PreviewAntiDegradeMode(account, AntiDegradeModeTLSCPS).Eligible)
	}
	require.True(t, antiDegradeStrategyProfile(AntiDegradeModeTLSCPS).Overlay)
	require.True(t, antiDegradeStrategyProfile(AntiDegradeModeTLSCPS).RequiresCPS)
	require.NotContains(t, RegisteredProtectionModes(), string(AntiDegradeModeTLSCPS))
}
