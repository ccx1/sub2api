//go:build unit

package service

import (
	"errors"
	"math"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

func TestVertexQuotaImportDefaultsRoundTripAndActualCreate(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled, settings.ProtectionEnabled, settings.CodexTicketEnabled = true, false, false
	settings.Extra = map[string]any{"quota_limit": 100.0, "quota_daily_limit": 10.0, "quota_weekly_limit": 50.0,
		"quota_daily_reset_mode": "fixed", "quota_daily_reset_hour": 0, "quota_reset_timezone": "UTC", "quota_notify_daily_enabled": false}
	settingService, _ := accountImportSettingsService(t, settings)
	_, err := settingService.UpdateAccountImportSettings(t.Context(), settings)
	require.NoError(t, err)
	stored, err := settingService.GetAccountImportSettings(t.Context())
	require.NoError(t, err)
	require.Equal(t, 0.0, stored.Extra["quota_daily_reset_hour"])
	for _, explicit := range []map[string]any{nil, {"quota_daily_limit": 0.0}, {"quota_daily_limit": nil}} {
		svc, repo := accountImportDefaultTestService(t, *stored)
		input := accountImportDefaultTestInput()
		input.Platform, input.Type, input.Extra = PlatformGemini, AccountTypeServiceAccount, explicit
		account, createErr := svc.CreateAccount(t.Context(), input)
		require.NoError(t, createErr)
		require.Same(t, account, repo.created)
		require.Equal(t, 100.0, account.GetQuotaLimit())
		require.Equal(t, 50.0, account.GetQuotaWeeklyLimit())
		if explicit == nil {
			require.Equal(t, 10.0, account.GetQuotaDailyLimit())
		} else {
			require.Zero(t, account.GetQuotaDailyLimit())
		}
		require.NotContains(t, account.Extra, "quota_used")
		require.True(t, account.SupportsAccountQuota())
	}
	// 普通账号不读取 Vertex 配额默认；旧配置不补写默认上限。
	svc, _ := accountImportDefaultTestService(t, *stored)
	plain, err := svc.CreateAccount(t.Context(), accountImportDefaultTestInput())
	require.NoError(t, err)
	require.Zero(t, plain.GetQuotaLimit())
}

func TestVertexQuotaBulkValidatesCompleteTargetBeforeWriting(t *testing.T) {
	for _, filtered := range []bool{false, true} {
		for _, invalid := range []*Account{nil, {ID: 2, Type: AccountTypeOAuth}} {
			good := &Account{ID: 1, Platform: PlatformGemini, Type: AccountTypeServiceAccount}
			repo := &accountRepoStubForBulkUpdate{getByIDAccounts: map[int64]*Account{1: good, 2: invalid}, listData: []Account{*good, {ID: 2}}, listResult: &pagination.PaginationResult{Total: 2}}
			input := &BulkUpdateAccountsInput{AccountIDs: []int64{1, 2}, Extra: map[string]any{"quota_daily_limit": 12.0}}
			if filtered {
				input.AccountIDs = nil
				input.Filters = &BulkUpdateAccountFilters{Platform: PlatformGemini}
			}
			_, err := (&adminServiceImpl{accountRepo: repo}).BulkUpdateAccounts(t.Context(), input)
			require.Error(t, err)
			require.Zero(t, repo.bulkUpdateCalls)
		}
	}
}

func TestVertexQuotaBulkIndependentFieldsAndClear(t *testing.T) {
	a := &Account{ID: 1, Platform: PlatformGemini, Type: AccountTypeServiceAccount, Extra: map[string]any{"quota_limit": 100.0}}
	for _, extra := range []map[string]any{{"quota_daily_limit": 0.0}, {"quota_weekly_limit": nil}, {"quota_notify_daily_enabled": false}, {"quota_daily_reset_hour": 0}} {
		repo := &accountRepoStubForBulkUpdate{getByIDAccounts: map[int64]*Account{1: a}}
		_, err := (&adminServiceImpl{accountRepo: repo}).BulkUpdateAccounts(t.Context(), &BulkUpdateAccountsInput{AccountIDs: []int64{1}, Extra: extra})
		require.NoError(t, err)
		for key, value := range extra {
			require.Equal(t, value, repo.lastBulkUpdate.Extra[key])
		}
		require.NotContains(t, repo.lastBulkUpdate.Extra, "quota_limit")
	}
	repo := &accountRepoStubForBulkUpdate{getByIDErrByID: map[int64]error{1: errors.New("lookup failed")}}
	_, err := (&adminServiceImpl{accountRepo: repo}).BulkUpdateAccounts(t.Context(), &BulkUpdateAccountsInput{AccountIDs: []int64{1}, Extra: map[string]any{"quota_limit": 5.0}})
	require.ErrorContains(t, err, "lookup failed")
	require.Zero(t, repo.bulkUpdateCalls)
}

func TestVertexQuotaSettingsRejectInvalidAndManagedFields(t *testing.T) {
	for _, patch := range []map[string]any{{"quota_limit": -1.0}, {"quota_limit": math.Inf(1)}, {"quota_daily_limit": "20"}, {"quota_weekly_reset_day": 7}, {"quota_daily_reset_hour": 24}, {"quota_reset_timezone": "unknown"}, {"quota_notify_daily_enabled": "true"}} {
		require.Error(t, validateAccountQuotaConfig(patch))
	}
	for _, key := range []string{"quota_used", "quota_daily_used", "quota_weekly_start"} {
		require.Error(t, validateAccountImportExtra(map[string]any{key: 5.0}))
	}
	require.NoError(t, validateAccountQuotaConfig(map[string]any{"quota_limit": nil, "quota_daily_limit": 0, "quota_notify_daily_enabled": false}))
}

func TestGeminiFamilyImageDefaultsAndEditDisable(t *testing.T) {
	for _, platform := range []string{PlatformGemini, PlatformAntigravity, PlatformGrok, PlatformOpenAI, PlatformComposite} {
		repo := &groupRepoStubForAdmin{}
		svc := &adminServiceImpl{groupRepo: repo}
		group, err := svc.CreateGroup(t.Context(), &CreateGroupInput{Name: "fixture", Platform: platform, RateMultiplier: 1})
		require.NoError(t, err)
		require.Equal(t, platform == PlatformGemini || platform == PlatformAntigravity || platform == PlatformGrok, group.AllowImageGeneration)
	}
	repo := &groupRepoStubForAdmin{getByID: &Group{ID: 1, Platform: PlatformGemini, AllowImageGeneration: true}}
	disabled := false
	group, err := (&adminServiceImpl{groupRepo: repo}).UpdateGroup(t.Context(), 1, &UpdateGroupInput{AllowImageGeneration: &disabled})
	require.NoError(t, err)
	require.False(t, group.AllowImageGeneration)
}
