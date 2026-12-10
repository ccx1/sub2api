//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestOpenAIModelAvailabilityCacheSimpleGroupsStayIsolated(t *testing.T) {
	first, second := int64(41), int64(42)
	repo := &countingModelAvailabilityRepo{mockAccountRepoForPlatform: &mockAccountRepoForPlatform{
		accounts: []Account{{
			ID: 7, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
			Status: StatusActive, Schedulable: true,
			AccountGroups: []AccountGroup{
				{GroupID: first, AllowedModels: []string{"gpt-5.5"}},
				{GroupID: second, AllowedModels: []string{"gpt-5.6-sol"}},
			},
		}},
	}}
	cfg := testConfig()
	cfg.RunMode = config.RunModeSimple
	cfg.SimpleMode.GroupIsolation = false
	svc := &OpenAIGatewayService{accountRepo: repo, cfg: cfg}
	ctx := context.Background()

	allowed := svc.DiagnoseModelAvailabilityForPlatform(ctx, &first, "gpt-5.5", PlatformOpenAI)
	denied := svc.DiagnoseModelAvailabilityForPlatform(ctx, &second, "gpt-5.5", PlatformOpenAI)
	require.True(t, allowed.HasModelSupport)
	require.False(t, denied.HasModelSupport, "shared pool cannot reuse another group's allowlist diagnosis")
	require.Equal(t, int64(2), repo.calls.Load())
	require.True(t, svc.DiagnoseModelAvailabilityForPlatform(ctx, &first, "gpt-5.5", PlatformOpenAI).HasModelSupport)
	require.Equal(t, int64(2), repo.calls.Load(), "same group/model still benefits from the cache")
}
