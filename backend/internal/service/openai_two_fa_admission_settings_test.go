//go:build unit

package service

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTwoFAAdmissionSettingsRoundTripAndImportScope(t *testing.T) {
	repo := &accountOpsSettingsStub{raw: `{}`}
	settings := NewSettingService(repo, nil)
	settings.SetDefaultSubscriptionGroupReader(&defaultSubGroupReaderStub{byID: map[int64]*Group{44: {ID: 44, Platform: PlatformOpenAI, Status: StatusActive}}})
	p, err := settings.GetOpenAITwoFAAdmission(t.Context())
	require.NoError(t, err)
	require.False(t, p.Enabled)
	p.Enabled, p.IsolationGroupID = true, 44
	require.NoError(t, settings.SaveOpenAITwoFAAdmission(t.Context(), *p))
	stored := repo.raw
	read, err := settings.GetOpenAITwoFAAdmission(t.Context())
	require.NoError(t, err)
	require.Equal(t, p, read)
	svc := &adminServiceImpl{settingService: settings}
	for _, first := range []bool{false, true} {
		account := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Concurrency: 9, Schedulable: true, Extra: map[string]any{"keep": true}}
		require.NoError(t, svc.prepareOpenAITwoFAAdmission(t.Context(), &CreateAccountInput{InitialOpenAITwoFA: first}, account))
		if first {
			require.Equal(t, 1, account.Concurrency)
			require.False(t, account.Schedulable)
			require.NotNil(t, account.InitialAdmissionPlan)
			require.Equal(t, true, account.Extra["keep"])
		} else {
			require.Equal(t, 9, account.Concurrency)
			require.True(t, account.Schedulable)
			require.Nil(t, account.InitialAdmissionPlan)
		}
	}
	require.Equal(t, stored, repo.raw, "imports must not rewrite global settings")
}

func TestTwoFAAdmissionRejectsPrivateOrInvalidGroupsWithoutSaving(t *testing.T) {
	for _, group := range []*Group{{ID: 44, Platform: PlatformOpenAI, Status: StatusActive, IsExclusive: true}, {ID: 44, Platform: PlatformAnthropic, Status: StatusActive}, {ID: 44, Platform: PlatformOpenAI, Status: "disabled"}} {
		repo := &accountOpsSettingsStub{raw: `{}`}
		settings := NewSettingService(repo, nil)
		settings.SetDefaultSubscriptionGroupReader(&defaultSubGroupReaderStub{byID: map[int64]*Group{44: group}})
		p := DefaultOpenAITwoFAAdmissionConfig()
		p.Enabled, p.IsolationGroupID = true, 44
		require.Error(t, settings.SaveOpenAITwoFAAdmission(t.Context(), p))
		require.JSONEq(t, `{}`, repo.raw)
	}
	for _, raw := range []string{`{"pass_count":0}`, `{"wait_seconds":0}`, `{"enabled":true}`} {
		repo := &accountOpsSettingsStub{raw: raw}
		_, err := NewSettingService(repo, nil).GetOpenAITwoFAAdmission(t.Context())
		require.Error(t, err)
	}
	forged := map[string]any{OpenAITwoFAAdmissionExtraKey: json.RawMessage(`{"phase":"passed"}`)}
	_, err := buildAccountForCreate(&CreateAccountInput{Platform: PlatformOpenAI, Type: AccountTypeOAuth}, forged)
	require.NoError(t, err)
	require.NotContains(t, forged, OpenAITwoFAAdmissionExtraKey)
}
