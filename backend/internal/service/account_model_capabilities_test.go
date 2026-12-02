package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestModelCapabilityImportRoundTripAndCreation(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled, settings.ProtectionEnabled, settings.CodexTicketEnabled = true, false, false
	settings.Extra = map[string]any{imageInputModelsExtraKey: []string{" vision-a ", "VISION-A", ""}, chatReasoningContentExtraKey: true}
	store, _ := accountImportSettingsService(t, settings)
	_, err := store.UpdateAccountImportSettings(context.Background(), settings)
	require.NoError(t, err)
	loaded, err := store.GetAccountImportSettings(context.Background())
	require.NoError(t, err)
	for _, explicit := range []bool{false, true} {
		svc, repo := accountImportDefaultTestService(t, *loaded)
		input := accountImportDefaultTestInput()
		input.Platform, input.Type = PlatformOpenAI, AccountTypeAPIKey
		input.Credentials = map[string]any{"api_key": "fixture-key"}
		if explicit {
			input.Extra = map[string]any{imageInputModelsExtraKey: []any{}, chatReasoningContentExtraKey: false}
		}
		created, err := svc.CreateAccount(context.Background(), input)
		require.NoError(t, err)
		require.Same(t, repo.created, created)
		require.Equal(t, !explicit, created.Extra[chatReasoningContentExtraKey])
		require.Equal(t, !explicit, accountDeclaresImageInputModel(created, "vision-a"))
		if explicit {
			require.Empty(t, created.Extra[imageInputModelsExtraKey])
		}
	}
}

func TestModelCapabilityImportApplicabilityAndOldDefaults(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Extra = map[string]any{imageInputModelsExtraKey: []string{"vision-a"}, chatReasoningContentExtraKey: true}
	for _, platform := range []string{PlatformOpenAI, PlatformDeepseek, PlatformOpenCodeGo, PlatformCommandCode, PlatformAnthropic} {
		for _, kind := range []string{AccountTypeAPIKey, AccountTypeOAuth} {
			input := &CreateAccountInput{Platform: platform, Type: kind}
			applyAccountImportModelCapabilities(input, &settings)
			_, image := input.Extra[imageInputModelsExtraKey]
			_, reasoning := input.Extra[chatReasoningContentExtraKey]
			require.Equal(t, imageInputModelsPlatform(platform), image)
			require.Equal(t, platform == PlatformOpenAI && kind == AccountTypeAPIKey, reasoning)
		}
	}
	input := &CreateAccountInput{Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	old := DefaultAccountImportSettings()
	applyAccountImportModelCapabilities(input, &old)
	require.Empty(t, input.Extra)
	vm := &CreateAccountInput{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Extra: map[string]any{AccountExecutionModeExtraKey: AccountExecutionModeVM2API}}
	applyAccountImportModelCapabilities(vm, &settings)
	require.Equal(t, []string{"vision-a"}, vm.Extra[imageInputModelsExtraKey])
	require.NotContains(t, vm.Extra, chatReasoningContentExtraKey)
}

func TestModelCapabilityBulkRejectsMixedAndPreservesPatch(t *testing.T) {
	for _, compatible := range []bool{false, true} {
		kind := AccountTypeOAuth
		if compatible {
			kind = AccountTypeAPIKey
		}
		repo := &accountRepoStubForBulkUpdate{getByIDAccounts: map[int64]*Account{
			1: {ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
			2: {ID: 2, Platform: PlatformOpenAI, Type: kind},
		}}
		svc := &adminServiceImpl{accountRepo: repo}
		patch := map[string]any{imageInputModelsExtraKey: []string{}, chatReasoningContentExtraKey: false}
		result, err := svc.BulkUpdateAccounts(context.Background(), &BulkUpdateAccountsInput{AccountIDs: []int64{1, 2}, Extra: patch})
		if compatible {
			require.NoError(t, err)
			require.Equal(t, 2, result.Success)
			require.Equal(t, patch, repo.lastBulkUpdate.Extra)
		} else {
			require.Error(t, err)
			require.Zero(t, repo.bulkUpdateCalls)
		}
	}
}

func TestModelCapabilityRejectsMalformedAndIneligible(t *testing.T) {
	for _, extra := range []map[string]any{
		{imageInputModelsExtraKey: "vision-a"}, {imageInputModelsExtraKey: []any{false}},
		{imageInputModelsExtraKey: nil}, {chatReasoningContentExtraKey: "true"},
	} {
		require.Error(t, normalizeAccountModelCapabilities(extra))
	}
	require.Error(t, validateAccountModelCapabilities(&Account{Platform: PlatformAnthropic}, map[string]any{imageInputModelsExtraKey: []string{}}))
	require.Error(t, validateAccountModelCapabilities(&Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth}, map[string]any{chatReasoningContentExtraKey: false}))
}

func TestModelCapabilityUpdateValidatesResultingIdentity(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		extra    map[string]any
		valid    bool
	}{
		{AccountTypeOAuth, AccountTypeAPIKey, map[string]any{chatReasoningContentExtraKey: true}, true},
		{AccountTypeAPIKey, AccountTypeOAuth, map[string]any{chatReasoningContentExtraKey: true}, false},
	} {
		err := validateAccountGatewayUpdate(&Account{Platform: PlatformOpenAI, Type: tc.from}, &UpdateAccountInput{Type: tc.to, Extra: tc.extra})
		require.Equal(t, tc.valid, err == nil)
	}
	for _, tc := range []struct {
		from, to string
		valid    bool
	}{
		{PlatformAnthropic, PlatformOpenAI, true}, {PlatformOpenAI, PlatformAnthropic, false},
	} {
		err := validateAccountGatewayUpdate(&Account{Platform: tc.from, Type: AccountTypeAPIKey}, &UpdateAccountInput{Platform: tc.to, Extra: map[string]any{imageInputModelsExtraKey: []string{"vision-a"}}})
		require.Equal(t, tc.valid, err == nil)
	}
}

func TestModelCapabilityExtraUpdateValidatesBeforeWriting(t *testing.T) {
	for _, tc := range []struct {
		kind  string
		extra map[string]any
		valid bool
	}{
		{AccountTypeOAuth, map[string]any{chatReasoningContentExtraKey: true}, false},
		{AccountTypeAPIKey, map[string]any{chatReasoningContentExtraKey: "true"}, false},
		{AccountTypeOAuth, map[string]any{imageInputModelsExtraKey: []any{7}}, false},
		{AccountTypeOAuth, map[string]any{imageInputModelsExtraKey: []string{"vision-a"}}, true},
		{AccountTypeAPIKey, map[string]any{chatReasoningContentExtraKey: false}, true},
	} {
		repo := &longContextBillingRepoStub{account: &Account{ID: 1, Platform: PlatformOpenAI, Type: tc.kind}}
		err := (&adminServiceImpl{accountRepo: repo}).UpdateAccountExtra(t.Context(), 1, tc.extra)
		require.Equal(t, tc.valid, err == nil)
		if tc.valid {
			require.Equal(t, 1, repo.updateExtraCalls)
		} else {
			require.Zero(t, repo.updateExtraCalls)
		}
	}
}
