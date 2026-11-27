//go:build unit

package service

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

func TestBulkSIWCAndUploadValidateAllTargetsBeforeWriting(t *testing.T) {
	for _, key := range []string{OpenAISIWCEnabledKey, OpenAIUploadTimeoutExtraKey} {
		for _, filtered := range []bool{false, true} {
			a := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
			b := &Account{ID: 2, Platform: PlatformAnthropic, Type: AccountTypeAPIKey}
			repo := &accountRepoStubForBulkUpdate{getByIDAccounts: map[int64]*Account{1: a, 2: b}, listData: []Account{*a, *b}, listResult: &pagination.PaginationResult{Total: 2}}
			value := any(30)
			if key == OpenAISIWCEnabledKey {
				value = false
			}
			input := &BulkUpdateAccountsInput{AccountIDs: []int64{1, 2}, Extra: map[string]any{key: value}}
			if filtered {
				input.AccountIDs = nil
				input.Filters = &BulkUpdateAccountFilters{Platform: PlatformOpenAI}
			}
			_, err := (&adminServiceImpl{accountRepo: repo}).BulkUpdateAccounts(t.Context(), input)
			require.Error(t, err)
			require.Zero(t, repo.bulkUpdateCalls)
			wantReads := []int64{1, 2}
			if key == OpenAISIWCEnabledKey {
				wantReads = []int64{1, 2, 1, 2}
			}
			require.Equal(t, wantReads, repo.getByIDCalled)
		}
	}
}

func TestBulkSIWCDisableAndUploadReset(t *testing.T) {
	a := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	repo := &accountRepoStubForBulkUpdate{getByIDAccounts: map[int64]*Account{1: a}}
	_, err := (&adminServiceImpl{accountRepo: repo}).BulkUpdateAccounts(t.Context(), &BulkUpdateAccountsInput{AccountIDs: []int64{1}, Extra: map[string]any{OpenAISIWCEnabledKey: false, OpenAIUploadTimeoutExtraKey: nil}})
	require.NoError(t, err)
	require.Equal(t, false, repo.lastBulkUpdate.Extra[OpenAISIWCEnabledKey])
	require.Contains(t, repo.lastBulkUpdate.Extra, OpenAIUploadTimeoutExtraKey)
	require.Nil(t, repo.lastBulkUpdate.Extra[OpenAIUploadTimeoutExtraKey])
}

func TestBulkAnthropicIdentityRejectsIncompatibleLaterTarget(t *testing.T) {
	a := &Account{ID: 1, Platform: PlatformAnthropic, Type: AccountTypeAPIKey}
	b := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	repo := &accountRepoStubForBulkUpdate{getByIDAccounts: map[int64]*Account{1: a, 2: b}}
	_, err := (&adminServiceImpl{accountRepo: repo}).BulkUpdateAccounts(t.Context(), &BulkUpdateAccountsInput{AccountIDs: []int64{1, 2}, Extra: map[string]any{anthropicStripClaudeCodeIdentityExtraKey: true}})
	require.Error(t, err)
	require.Zero(t, repo.bulkUpdateCalls)
}
