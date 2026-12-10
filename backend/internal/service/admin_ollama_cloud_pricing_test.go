//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestAdminOllamaPricingBulkChecksAllBeforeWrite(t *testing.T) {
	account := func(id int64, model string) *Account {
		return &Account{ID: id, Platform: PlatformOllamaCloud, Type: AccountTypeAPIKey, Status: StatusActive,
			Extra: map[string]any{OllamaCloudAllowedModelsExtraKey: []any{model}}}
	}
	repo := &accountRepoStubForBulkUpdate{getByIDsAccounts: []*Account{account(1, "gpt-oss:120b"), account(2, "unknown-ollama-name")}}
	svc := &adminServiceImpl{accountRepo: repo, billingService: NewBillingService(&config.Config{}, nil)}
	_, err := svc.BulkUpdateAccounts(context.Background(), &BulkUpdateAccountsInput{AccountIDs: []int64{1, 2}, Schedulable: new(true)})
	requireApplicationErrorReason(t, err, "MODEL_PRICING_MISSING")
	require.Zero(t, repo.bulkUpdateCalls)
	require.False(t, repo.getByIDsAccounts[0].Schedulable)
	require.Empty(t, repo.updatedAccounts)
}

func newOllamaGateAdminRepoStub() *accountRepoStubForBulkUpdate {
	return &accountRepoStubForBulkUpdate{getByIDAccounts: make(map[int64]*Account)}
}

func seedOllamaGateAccount(t *testing.T, repo *accountRepoStubForBulkUpdate, mutate func(*Account)) *Account {
	t.Helper()
	account := &Account{ID: 1, Platform: PlatformOllamaCloud, Type: AccountTypeAPIKey, Status: StatusActive}
	mutate(account)
	repo.getByIDAccounts[account.ID] = account
	return account
}

func requireModelPricingMissing(t *testing.T, err error) {
	t.Helper()
	requireApplicationErrorReason(t, err, "MODEL_PRICING_MISSING")
}

func TestOllamaCloudAPIKeyOnlySave(t *testing.T) {
	repo := newOllamaGateAdminRepoStub()
	billing := NewBillingService(&config.Config{}, nil)
	svc := NewAccountServiceWithPricing(repo, nil, billing)
	req := CreateAccountRequest{Platform: PlatformOllamaCloud, Type: AccountTypeAPIKey, Name: "ollama",
		Extra: map[string]any{OllamaCloudAllowedModelsExtraKey: []any{"gpt-oss:120b"}}}
	admin := &adminServiceImpl{accountRepo: repo, billingService: billing}
	for _, kind := range []string{AccountTypeOAuth, AccountTypeSetupToken, AccountTypeServiceAccount} {
		req.Type = kind
		_, err := svc.Create(context.Background(), req)
		require.ErrorContains(t, err, "apikey")
		_, err = admin.CreateAccount(context.Background(), &CreateAccountInput{Platform: req.Platform, Type: kind, Name: req.Name, SkipDefaultGroupBind: true})
		require.ErrorContains(t, err, "apikey")
		require.Nil(t, repo.createAccount)
	}
	req.Type = AccountTypeAPIKey
	_, err := NewAccountService(repo, nil).Create(context.Background(), req)
	requireApplicationErrorReason(t, err, "MODEL_PRICING_UNAVAILABLE")
	_, err = svc.Create(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, AccountTypeAPIKey, repo.createAccount.Type)
}

func TestAdminOllamaPricingExtraClearAndMissingDependency(t *testing.T) {
	account := &Account{ID: 1, Platform: PlatformOllamaCloud, Type: AccountTypeAPIKey,
		Extra: map[string]any{OllamaCloudAllowedModelsExtraKey: []any{"gpt-oss:120b"}}}
	svc := &adminServiceImpl{accountRepo: &accountRepoStubForBulkUpdate{getByIDAccounts: map[int64]*Account{1: account}}}
	clearList := map[string]any{OllamaCloudAllowedModelsExtraKey: nil}
	err := svc.UpdateAccountExtra(context.Background(), 1, clearList)
	requireApplicationErrorReason(t, err, "MODEL_PRICING_UNAVAILABLE")
	svc.billingService = NewBillingService(&config.Config{}, nil)
	err = svc.UpdateAccountExtra(context.Background(), 1, clearList)
	requireApplicationErrorReason(t, err, "MODEL_PRICING_MISSING")
	require.Equal(t, []any{"gpt-oss:120b"}, account.Extra[OllamaCloudAllowedModelsExtraKey])
	require.NoError(t, svc.validateOllamaPricingPatch(account, &BulkUpdateAccountsInput{Name: "maintenance"}))
}
