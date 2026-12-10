//go:build unit

package service

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSharedSchedulingAndSessionCreateAndUpdatePayload(t *testing.T) {
	svc, repo, in := sharedDailyCooldownFixture()
	in.Platform = PlatformOpenAI
	in.AccountSchedulingThreshold = json.RawMessage(`100`)
	in.OpenAIChatSessionID = new(false)
	view, err := svc.Create(t.Context(), 7, in)
	require.NoError(t, err)
	require.Equal(t, 100, *view.AccountSchedulingThreshold)
	require.NotNil(t, view.OpenAIChatSessionID)
	require.False(t, *view.OpenAIChatSessionID)
	require.Equal(t, float64(100), repo.accounts.account.Credentials[accountSchedulingThresholdCredentialKey])
	require.Equal(t, int64(7), repo.accounts.account.Extra[SharedPoolOwnerKey])
	in.Credentials = nil
	in.AccountSchedulingThreshold = json.RawMessage(`null`)
	in.OpenAIChatSessionID = new(true)
	_, err = svc.Update(t.Context(), 7, 1, in)
	require.NoError(t, err)
	require.JSONEq(t, `null`, string(repo.last.AccountSchedulingThreshold))
	require.True(t, *repo.last.OpenAIChatSessionID)
	require.Nil(t, repo.last.Credentials, "仅修改调度配置不得触发重授权和覆盖凭据")
	in.AccountSchedulingThreshold, in.OpenAIChatSessionID = nil, nil
	_, err = svc.Update(t.Context(), 7, 1, in)
	require.NoError(t, err)
	require.Nil(t, repo.last.AccountSchedulingThreshold)
	require.Nil(t, repo.last.OpenAIChatSessionID)
	before := repo.updateCalls
	_, err = svc.Update(t.Context(), 8, 1, in)
	require.ErrorIs(t, err, ErrSharedPoolAccountNotFound)
	require.Equal(t, before, repo.updateCalls)
}

func TestSharedSchedulingAndSessionRejectInvalidBeforeWrites(t *testing.T) {
	for _, raw := range []string{`0`, `101`, `80.5`, `"80"`, `false`, `[]`, `{}`} {
		svc, repo, in := sharedDailyCooldownFixture()
		in.Platform, in.AccountSchedulingThreshold = PlatformOpenAI, json.RawMessage(raw)
		_, err := svc.Create(t.Context(), 7, in)
		require.Error(t, err, raw)
		require.Zero(t, repo.creates)
	}
	for _, platform := range []string{PlatformGemini, PlatformAntigravity} {
		for _, raw := range []string{`80`, `null`} {
			svc, repo, in := sharedDailyCooldownFixture()
			in.Platform, in.AccountSchedulingThreshold = platform, json.RawMessage(raw)
			_, err := svc.Create(t.Context(), 7, in)
			require.Error(t, err)
			require.Zero(t, repo.creates)
		}
	}
	for _, enabled := range []bool{false, true} {
		svc, repo, in := sharedDailyCooldownFixture()
		in.OpenAIChatSessionID = &enabled
		_, err := svc.Create(t.Context(), 7, in)
		require.Error(t, err, "不适用平台的false也不能静默接受")
		require.Zero(t, repo.creates)
	}
}

func TestSharedSchedulingCredentialNullWinsOverFlatValue(t *testing.T) {
	svc, repo, in := sharedDailyCooldownFixture()
	in.Platform, in.AccountSchedulingThreshold = PlatformOpenAI, json.RawMessage(`90`)
	in.Credentials[accountSchedulingThresholdCredentialKey] = nil
	view, err := svc.Create(t.Context(), 7, in)
	require.NoError(t, err)
	require.Contains(t, repo.accounts.account.Credentials, accountSchedulingThresholdCredentialKey)
	require.Nil(t, repo.accounts.account.Credentials[accountSchedulingThresholdCredentialKey])
	require.Nil(t, view.AccountSchedulingThreshold)
	require.False(t, *view.OpenAIChatSessionID)
}
