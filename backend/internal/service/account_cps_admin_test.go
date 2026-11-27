//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAICPSBulkRejectsSpecialAccountsBeforeWrite(t *testing.T) {
	for _, mode := range []string{OpenAIAuthModePersonalAccessToken, OpenAIAuthModeAgentIdentity} {
		account := ticketTestAccount(41)
		account.Credentials[openAIAuthModeCredentialKey] = mode
		repo := &accountRepoStubForBulkUpdate{getByIDsAccounts: []*Account{account}, getByIDAccounts: map[int64]*Account{account.ID: account}}
		svc := &adminServiceImpl{accountRepo: repo}
		_, err := svc.BulkUpdateAccounts(context.Background(), &BulkUpdateAccountsInput{AccountIDs: []int64{41}, Extra: map[string]any{OpenAICPSEnabledExtraKey: true}})
		require.Error(t, err)
		requireApplicationErrorReason(t, err, "OPENAI_CPS_ACCOUNT_INELIGIBLE")
		require.True(t, repo.getByIDsCalled)
		require.Zero(t, repo.bulkUpdateCalls)
	}
}

func TestOpenAICPSBulkPreservesIndependentTicketFlag(t *testing.T) {
	account := ticketTestAccount(41)
	account.Extra = map[string]any{OpenAICPSEnabledExtraKey: true, OpenAICPSTicketEnabledExtraKey: true}
	repo := &accountRepoStubForBulkUpdate{getByIDsAccounts: []*Account{account}}
	svc := &adminServiceImpl{accountRepo: repo}
	_, err := svc.BulkUpdateAccounts(context.Background(), &BulkUpdateAccountsInput{AccountIDs: []int64{41}, Extra: map[string]any{OpenAICPSTicketEnabledExtraKey: false}})
	require.NoError(t, err)
	require.Equal(t, 1, repo.bulkUpdateCalls)
	require.Equal(t, false, repo.lastBulkUpdate.Extra[OpenAICPSTicketEnabledExtraKey])
	require.NotContains(t, repo.lastBulkUpdate.Extra, OpenAICPSEnabledExtraKey)
	require.True(t, account.IsOpenAICPSCodexTicketEnabled(), "预校验不改写目标快照")
}

func TestOpenAICPSBulkRejectsMalformedBeforeLoadingOrWriting(t *testing.T) {
	repo := &accountRepoStubForBulkUpdate{}
	svc := &adminServiceImpl{accountRepo: repo}
	_, err := svc.BulkUpdateAccounts(context.Background(), &BulkUpdateAccountsInput{AccountIDs: []int64{41}, Extra: map[string]any{OpenAICPSEnabledExtraKey: "true"}})
	require.Error(t, err)
	require.False(t, repo.getByIDsCalled)
	require.Zero(t, repo.bulkUpdateCalls)
}

func TestOpenAICPSExtraUpdateRejectsSpecialAccount(t *testing.T) {
	account := ticketTestAccount(41)
	id := int64(9)
	account.ParentAccountID = &id
	repo := &accountRepoStubForBulkUpdate{getByIDAccounts: map[int64]*Account{41: account}}
	svc := &adminServiceImpl{accountRepo: repo}
	err := svc.UpdateAccountExtra(context.Background(), 41, map[string]any{OpenAICPSEnabledExtraKey: true})
	require.Error(t, err)
	require.False(t, account.IsOpenAICPSModeEnabled())
}

func TestOpenAICPSExtraUpdateRejectsOtherModeBeforeWrite(t *testing.T) {
	for _, key := range []string{excelBPSExtraKey, PrismBrowserEnabledKey} {
		t.Run(key, func(t *testing.T) {
			account := ticketTestAccount(41)
			account.Extra = map[string]any{OpenAICPSEnabledExtraKey: true}
			repo := &prismExtraRepo{account: account}
			svc := &adminServiceImpl{accountRepo: repo}
			err := svc.UpdateAccountExtra(t.Context(), account.ID, map[string]any{key: true})
			require.ErrorContains(t, err, "CPS")
			require.Nil(t, repo.updates, "冲突时不能写入配置或禁用票据")
		})
	}
}

func TestOpenAICPSExtraUpdateAllowsAtomicModeSwitchAndRemediation(t *testing.T) {
	for _, patch := range []map[string]any{
		{OpenAICPSEnabledExtraKey: false, PrismBrowserEnabledKey: true},
		{PrismBrowserEnabledKey: false},
		{OpenAICPSEnabledExtraKey: false},
	} {
		account := ticketTestAccount(41)
		account.Extra = map[string]any{OpenAICPSEnabledExtraKey: true, PrismBrowserEnabledKey: true, OpenAICPSTicketEnabledExtraKey: true}
		repo := &prismExtraRepo{account: account}
		svc := &adminServiceImpl{accountRepo: repo}
		require.NoError(t, svc.UpdateAccountExtra(t.Context(), account.ID, patch))
		require.NotNil(t, repo.updates)
		require.True(t, account.Extra[OpenAICPSTicketEnabledExtraKey].(bool), "切换请求模式保留独立借票偏好")
	}
}
