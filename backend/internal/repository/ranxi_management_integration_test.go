//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestDomesticProbeManualPauseFenceAndAutomaticRecovery(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	account := mustCreateAccount(t, client, &service.Account{Name: "route-" + uuid.NewString(), Platform: service.PlatformDeepseek, Type: service.AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "synthetic", "base_url": "https://api.deepseek.com"}, Extra: map[string]any{"domestic_route_auto_schedule": true}, Status: service.StatusActive, Schedulable: true})
	r := &accountRepository{client: client, sql: integrationDB}
	claims, err := r.ClaimDomesticRouteProbes(ctx)
	require.NoError(t, err)
	var claim service.DomesticRouteClaim
	for _, c := range claims {
		if c.AccountID == account.ID {
			claim = c
		}
	}
	require.Equal(t, account.ID, claim.AccountID)
	_, err = integrationDB.ExecContext(ctx, `UPDATE accounts SET schedulable=false,updated_at=updated_at+INTERVAL '1 microsecond' WHERE id=$1`, account.ID)
	require.NoError(t, err)
	require.NoError(t, r.ApplyDomesticRouteProbe(ctx, claim, true))
	var schedulable bool
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT schedulable FROM accounts WHERE id=$1`, account.ID).Scan(&schedulable))
	require.False(t, schedulable, "late probe must preserve manual pause")
	_, err = integrationDB.ExecContext(ctx, `UPDATE accounts SET schedulable=true,extra=extra-'domestic_route_probe_claim',updated_at=NOW() WHERE id=$1`, account.ID)
	require.NoError(t, err)
	claims, err = r.ClaimDomesticRouteProbes(ctx)
	require.NoError(t, err)
	for _, c := range claims {
		if c.AccountID == account.ID {
			claim = c
		}
	}
	require.NoError(t, r.ApplyDomesticRouteProbe(ctx, claim, false))
	var version time.Time
	var extra []byte
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT updated_at,extra FROM accounts WHERE id=$1`, account.ID).Scan(&version, &extra))
	var state map[string]any
	require.NoError(t, json.Unmarshal(extra, &state))
	require.NotNil(t, state["domestic_route_probe"])
	require.NoError(t, r.ApplyDomesticRouteProbe(ctx, service.DomesticRouteClaim{AccountID: account.ID, ClaimedAt: claim.ClaimedAt, Version: version, Schedulable: false}, true))
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT schedulable FROM accounts WHERE id=$1`, account.ID).Scan(&schedulable))
	require.True(t, schedulable, "only the probe's unchanged auto-pause can recover")
}

func TestModelWhitelistAtomicCASPreservesUnrelatedCredentials(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	account := mustCreateAccount(t, client, &service.Account{Name: "models-" + uuid.NewString(), Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Credentials: map[string]any{"api_key": "synthetic", "base_url": "https://example.test", "header_overrides": map[string]any{"x-local": "keep"}}, Extra: map[string]any{"local": "keep"}})
	r := &accountRepository{client: client, sql: integrationDB}
	loaded, err := r.GetByID(ctx, account.ID)
	require.NoError(t, err)
	require.NoError(t, r.ApplyAccountModelWhitelist(ctx, loaded, map[string]string{"model": "model"}))
	updated, err := r.GetByID(ctx, account.ID)
	require.NoError(t, err)
	require.Equal(t, "synthetic", updated.GetCredential("api_key"))
	require.Equal(t, "keep", updated.Extra["local"])
	require.Equal(t, "model", updated.GetModelMapping()["model"])
	require.ErrorContains(t, r.ApplyAccountModelWhitelist(ctx, loaded, map[string]string{"stale": "stale"}), "changed")
	latest, err := r.GetByID(ctx, account.ID)
	require.NoError(t, err)
	require.NotContains(t, latest.GetModelMapping(), "stale")
}

func TestAccountPlatformTransitionAtomicGroupsAndStaleVersion(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	oldGroup := mustCreateGroup(t, client, &service.Group{Name: "old-" + uuid.NewString(), Platform: service.PlatformOpenAI, Status: service.StatusActive})
	newGroup := mustCreateGroup(t, client, &service.Group{Name: "new-" + uuid.NewString(), Platform: service.PlatformQwen, Status: service.StatusActive})
	account := mustCreateAccount(t, client, &service.Account{Name: "switch-" + uuid.NewString(), Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true,
		Credentials: map[string]any{"api_key": "synthetic", "base_url": "https://example.test"}, Extra: map[string]any{"random_proxy_enabled": true, "openai_runtime": "old"}})
	r := &accountRepository{client: client, sql: integrationDB}
	require.NoError(t, r.BindGroups(ctx, account.ID, []int64{oldGroup.ID}))
	loaded, err := r.GetByID(ctx, account.ID)
	require.NoError(t, err)
	version := &service.AccountPlatformChangeVersion{Platform: loaded.Platform, Type: loaded.Type, UpdatedAt: loaded.UpdatedAt}
	loaded.Platform = service.PlatformQwen
	loaded.GroupIDs = []int64{newGroup.ID}
	loaded.Extra = service.AccountPlatformPortableExtra(loaded.Extra)
	_, err = integrationDB.ExecContext(ctx, `UPDATE groups SET platform='anthropic' WHERE id=$1`, newGroup.ID)
	require.NoError(t, err)
	require.ErrorContains(t, r.UpdateWithAccountBillingSettings(service.WithAccountPlatformChangeVersion(ctx, version), loaded, service.AccountBillingSettingsUpdate{}), "incompatible")
	unchanged, err := r.GetByID(ctx, account.ID)
	require.NoError(t, err)
	require.Equal(t, service.PlatformOpenAI, unchanged.Platform)
	require.Equal(t, []int64{oldGroup.ID}, unchanged.GroupIDs)
	_, err = integrationDB.ExecContext(ctx, `UPDATE groups SET platform='qwen',status='inactive' WHERE id=$1`, newGroup.ID)
	require.NoError(t, err)
	require.ErrorContains(t, r.UpdateWithAccountBillingSettings(service.WithAccountPlatformChangeVersion(ctx, version), loaded, service.AccountBillingSettingsUpdate{}), "incompatible")
	_, err = integrationDB.ExecContext(ctx, `UPDATE groups SET status='active',require_oauth_only=true WHERE id=$1`, newGroup.ID)
	require.NoError(t, err)
	require.ErrorContains(t, r.UpdateWithAccountBillingSettings(service.WithAccountPlatformChangeVersion(ctx, version), loaded, service.AccountBillingSettingsUpdate{}), "incompatible")
	_, err = integrationDB.ExecContext(ctx, `UPDATE groups SET require_oauth_only=false WHERE id=$1`, newGroup.ID)
	require.NoError(t, err)
	require.NoError(t, r.UpdateWithAccountBillingSettings(service.WithAccountPlatformChangeVersion(ctx, version), loaded, service.AccountBillingSettingsUpdate{}))
	updated, err := r.GetByID(ctx, account.ID)
	require.NoError(t, err)
	require.Equal(t, service.PlatformQwen, updated.Platform)
	require.Equal(t, []int64{newGroup.ID}, updated.GroupIDs)
	require.Equal(t, true, updated.Extra["random_proxy_enabled"])
	require.NotContains(t, updated.Extra, "openai_runtime")
	loaded.Platform = service.PlatformAnthropic
	require.ErrorContains(t, r.UpdateWithAccountBillingSettings(service.WithAccountPlatformChangeVersion(ctx, version), loaded, service.AccountBillingSettingsUpdate{}), "changed")
	updated, err = r.GetByID(ctx, account.ID)
	require.NoError(t, err)
	require.Equal(t, service.PlatformQwen, updated.Platform)
	require.Equal(t, []int64{newGroup.ID}, updated.GroupIDs)
}

func TestOAuthImportPausedSurvivesSuccessfulTwoFAAdmission(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	policy := service.OpenAITwoFAAdmissionConfig{ModelID: "gpt-6.1-sol", PassCount: 1, PassedConcurrency: 8}
	state := service.OpenAITwoFAAdmissionState{PlanID: 902, Phase: "pending", Policy: policy}
	account := mustCreateAccount(t, client, &service.Account{Name: "paused-" + uuid.NewString(), Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Concurrency: 1, Status: service.StatusActive,
		Extra: map[string]any{service.OpenAITwoFAAdmissionExtraKey: state, service.OAuthImportSchedulingPausedKey: true}})
	_, err := integrationDB.ExecContext(ctx, `UPDATE accounts SET schedulable=false WHERE id=$1`, account.ID)
	require.NoError(t, err)
	tx, err := integrationDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	plan := &service.ScheduledTestPlan{ID: 902, AccountID: account.ID, PelicanConfig: &service.PelicanTestConfig{Quality: &service.QualityPolicy{Admission: &policy}}}
	action, err := applyOpenAITwoFAAdmissionOutcome(ctx, tx, plan, time.Now().Add(15*time.Minute), "passed")
	require.NoError(t, err)
	require.Equal(t, "admission_passed", action)
	require.NoError(t, tx.Commit())
	var schedulable bool
	var concurrency int
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT schedulable,concurrency FROM accounts WHERE id=$1`, account.ID).Scan(&schedulable, &concurrency))
	require.False(t, schedulable, "a successful late admission cannot enable paused import")
	require.Equal(t, 8, concurrency)
}

func TestBulkVideosPreservesEachAccountCapabilityConfiguration(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	r := &accountRepository{client: client, sql: integrationDB}
	for _, caps := range []any{[]any{"seedance", "chat_completions"}, map[string]any{"chat_completions": false, "embeddings": true}, nil, []any{}, map[string]any{}} {
		credentials := map[string]any{"api_key": "synthetic", "base_url": "https://example.test"}
		if caps != nil {
			credentials["openai_capabilities"] = caps
		}
		account := mustCreateAccount(t, client, &service.Account{Name: "caps-" + uuid.NewString(), Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Credentials: credentials})
		for _, enabled := range []bool{true, false} {
			_, err := r.BulkUpdate(ctx, []int64{account.ID}, service.AccountBulkUpdate{Credentials: map[string]any{"openai_capabilities": map[string]any{"videos": enabled}}})
			require.NoError(t, err)
			updated, err := r.GetByID(ctx, account.ID)
			require.NoError(t, err)
			require.Equal(t, enabled, updated.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityVideos))
			if values, ok := caps.([]any); ok && len(values) > 0 {
				require.True(t, updated.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilitySeedance))
			}
			if values, ok := caps.(map[string]any); ok && len(values) > 0 {
				require.False(t, updated.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityChatCompletions))
				require.True(t, updated.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityEmbeddings))
			}
			inherited := caps == nil
			if values, ok := caps.([]any); ok && len(values) == 0 {
				inherited = true
			}
			if values, ok := caps.(map[string]any); ok && len(values) == 0 {
				inherited = true
			}
			if inherited {
				require.True(t, updated.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityChatCompletions))
				require.True(t, updated.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityEmbeddings))
				require.True(t, updated.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityResponses))
				require.True(t, updated.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityAlphaSearch))
			}
		}
	}
}
