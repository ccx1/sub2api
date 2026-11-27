//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

func TestAccountImportGroupSyncSettingsRoundTripAndOldDefault(t *testing.T) {
	svc, repo := accountImportSettingsService(t, DefaultAccountImportSettings())
	old, err := svc.GetAccountImportSettings(context.Background())
	require.NoError(t, err)
	require.False(t, old.ProbeEnabled)
	require.False(t, old.GroupSyncEnabled)
	old.ProbeEnabled, old.GroupSyncEnabled = true, true
	saved, err := svc.UpdateAccountImportSettings(context.Background(), *old)
	require.NoError(t, err)
	again, err := svc.GetAccountImportSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, saved, again)
	old.ProbeEnabled = false
	_, err = svc.UpdateAccountImportSettings(context.Background(), *old)
	require.ErrorIs(t, err, ErrUpstreamBillingGroupSyncRequiresProbe)
	require.Equal(t, 1, repo.writes)
}

func TestAccountImportHeaderDefaultsAreAtomicAndAPIKeyOnly(t *testing.T) {
	for _, tc := range []struct {
		name, accountType string
		explicit          map[string]any
		want              bool
	}{
		{name: "API key inherits", accountType: AccountTypeAPIKey, want: true},
		{name: "OAuth unchanged", accountType: AccountTypeOAuth},
		{name: "explicit disabled wins", accountType: AccountTypeAPIKey, explicit: map[string]any{credKeyHeaderOverrideEnabled: false}},
		{name: "explicit map wins as a family", accountType: AccountTypeAPIKey, explicit: map[string]any{credKeyHeaderOverrides: map[string]any{"x-file": "file"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := DefaultAccountImportSettings()
			settings.Enabled = true
			settings.Credentials = map[string]any{credKeyHeaderOverrideEnabled: true, credKeyHeaderOverrides: map[string]any{"x-user": "{{user_id}}"}}
			svc, _ := accountImportDefaultTestService(t, settings)
			input := accountImportDefaultTestInput()
			input.Type = tc.accountType
			input.Credentials = map[string]any{"api_key": "fixture", "access_token": "fixture"}
			for key, value := range tc.explicit {
				input.Credentials[key] = value
			}
			account, err := svc.CreateAccount(context.Background(), input)
			require.NoError(t, err)
			require.Equal(t, tc.want, account.IsHeaderOverrideEnabled())
			if tc.want {
				require.Equal(t, "{{user_id}}", account.GetHeaderOverrides()["x-user"])
			} else {
				require.NotContains(t, account.GetHeaderOverrides(), "x-user")
			}
		})
	}
	settings := DefaultAccountImportSettings()
	settings.Credentials = map[string]any{credKeyHeaderOverrideEnabled: true, credKeyHeaderOverrides: map[string]any{"Authorization": "secret"}}
	svc, _ := accountImportSettingsService(t, DefaultAccountImportSettings())
	_, err := svc.UpdateAccountImportSettings(context.Background(), settings)
	require.Error(t, err, "saved defaults must enforce the same forbidden-header contract")
}

func TestAccountImportGroupSyncActuallyCreatesOnlyEligibleAccounts(t *testing.T) {
	for _, tc := range []struct {
		name, accountType    string
		probe, group         *bool
		wantProbe, wantGroup bool
	}{
		{"default API key", AccountTypeAPIKey, nil, nil, true, true},
		{"explicit probe off", AccountTypeAPIKey, probeBool(false), nil, false, false},
		{"explicit group off", AccountTypeAPIKey, nil, probeBool(false), true, false},
		{"OAuth", AccountTypeOAuth, nil, nil, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := DefaultAccountImportSettings()
			settings.Enabled, settings.ProbeEnabled, settings.GroupSyncEnabled = true, true, true
			svc, repo := accountImportDefaultTestService(t, settings)
			input := accountImportDefaultTestInput()
			input.Type, input.ProbeEnabled, input.GroupSyncEnabled = tc.accountType, tc.probe, tc.group
			input.Credentials = map[string]any{"api_key": "fixture", "access_token": "fixture", "base_url": "https://relay.example"}
			account, err := svc.CreateAccount(context.Background(), input)
			require.NoError(t, err)
			require.Same(t, repo.created, account)
			require.Equal(t, tc.wantProbe, upstreamBillingProbeEnabled(account))
			group, _ := account.Extra[UpstreamBillingGroupSyncEnabledExtraKey].(bool)
			require.Equal(t, tc.wantGroup, group)
		})
	}
}

func probeBool(value bool) *bool { return &value }

func TestBulkUpstreamGroupSyncUsesCompleteTargetsAndExplicitIntent(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		group, probe          *bool
		invalid, vm, filtered bool
		wantErr               bool
	}{
		{name: "enable", group: probeBool(true)},
		{name: "disable", group: probeBool(false)},
		{name: "probe disabled", probe: probeBool(false)},
		{name: "incompatible late target", group: probeBool(true), invalid: true, wantErr: true},
		{name: "VM late target", group: probeBool(true), vm: true, wantErr: true},
		{name: "filtered", group: probeBool(true), filtered: true},
		{name: "explicit conflict", group: probeBool(true), probe: probeBool(false), wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
			second := &Account{ID: 2, Platform: PlatformGemini, Type: AccountTypeAPIKey}
			if tc.invalid {
				second.Type = AccountTypeOAuth
			}
			if tc.vm {
				second.Extra = map[string]any{AccountExecutionModeExtraKey: AccountExecutionModeVM2API}
			}
			repo := &accountRepoStubForBulkUpdate{getByIDsAccounts: []*Account{first, second}, getByIDAccounts: map[int64]*Account{1: first, 2: second},
				listData: []Account{*first, *second}, listResult: &pagination.PaginationResult{Total: 2}}
			input := &BulkUpdateAccountsInput{AccountIDs: []int64{1, 2}, GroupSyncEnabled: tc.group, ProbeEnabled: tc.probe}
			if tc.filtered {
				input.AccountIDs = nil
				input.Filters = &BulkUpdateAccountFilters{Platform: PlatformOpenAI}
			}
			result, err := (&adminServiceImpl{accountRepo: repo}).BulkUpdateAccounts(context.Background(), input)
			if tc.wantErr {
				require.Error(t, err)
				require.Zero(t, repo.bulkUpdateCalls)
				return
			}
			require.NoError(t, err)
			require.Equal(t, 2, result.Success)
			require.Equal(t, []int64{1, 2}, repo.bulkUpdateIDs)
			if tc.probe != nil && !*tc.probe {
				require.Equal(t, false, repo.lastBulkUpdate.Extra[UpstreamBillingGroupSyncEnabledExtraKey])
			} else if tc.group != nil {
				require.Equal(t, *tc.group, repo.lastBulkUpdate.Extra[UpstreamBillingGroupSyncEnabledExtraKey])
			}
		})
	}
}

type billingPreviewRandomRepo struct {
	AccountRepository
	proxy *Proxy
	err   error
}

func (r *billingPreviewRandomRepo) SelectRandomActiveProxy(context.Context) (*Proxy, error) {
	return r.proxy, r.err
}

func TestUpstreamGroupPreviewKeepsProxyAndIdentityBoundaries(t *testing.T) {
	for _, policy := range []string{RandomProxyEmptyPoolPolicyReject, RandomProxyEmptyPoolPolicyDirect} {
		t.Run(policy, func(t *testing.T) {
			upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"object":"sub2api.key_billing","schema_version":1,"billing_scope":"token","group_name":"safe"}`))}}
			repo := &billingPreviewRandomRepo{}
			svc := newUpstreamBillingProbeTestService(repo, upstream, nil)
			account := &Account{ID: 7, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
				Credentials: map[string]any{"api_key": "fixture", "base_url": "https://relay.example", "header_override_enabled": true, "header_overrides": map[string]any{"x-user": "{{user_id}}", "x-static": "safe"}},
				Extra:       map[string]any{ProxyModeExtraKey: ProxyModeRandom, RandomProxyEmptyPoolPolicyExtraKey: policy}}
			ctx := WithHeaderOverrideRequestScope(context.Background(), 42, 43, nil)
			group, err := svc.PreviewGroup(ctx, account)
			if policy == RandomProxyEmptyPoolPolicyReject {
				require.ErrorIs(t, err, ErrRandomProxyUnavailable)
				require.Empty(t, upstream.requests)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "safe", group.Name)
			require.Empty(t, headerValuesFold(upstream.lastReq.Header, "x-user"))
			require.Equal(t, []string{"safe"}, headerValuesFold(upstream.lastReq.Header, "x-static"))
			require.Nil(t, account.ProxyID, "preview must not persist a runtime proxy")
		})
	}
}

func TestUpstreamGroupPreviewVMAndTransportErrorsDoNotSendCredentials(t *testing.T) {
	upstream := &httpUpstreamRecorder{err: errors.New("unavailable")}
	svc := newUpstreamBillingProbeTestService(nil, upstream, nil)
	account := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Extra: map[string]any{"execution_mode": "vm2api"}}
	_, err := svc.PreviewGroup(context.Background(), account)
	require.Error(t, err)
	require.Empty(t, upstream.requests)
}
