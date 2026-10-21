package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func cpsScopeSchedulerAccount() *Account {
	account := ticketTestAccount(901)
	account.Extra = map[string]any{OpenAICPSEnabledExtraKey: true, OpenAICPSTicketEnabledExtraKey: false}
	account.Credentials["model_mapping"] = map[string]any{"chat-alias": "gpt-6-astra"}
	return account
}

func cpsScopeImageContext() context.Context {
	return WithOpenAICPSRequestScope(context.Background(), []byte(`{"model":"chat-alias","tools":[{"type":"image_generation"}]}`))
}

func assertCPSScopeIsolated(t *testing.T, source, scoped *Account) {
	t.Helper()
	require.True(t, source.IsOpenAICPSModeEnabled())
	require.True(t, scoped.IsOpenAICPSModeEnabled())
	require.True(t, scoped.Extra[OpenAICPSEnabledExtraKey].(bool))
	require.Equal(t, openAITurnRouteFingerprint(source), openAITurnRouteFingerprint(scoped))
}

func TestOpenAICPSScopeImagesUseOriginalModelAndExplicitTicketSwitch(t *testing.T) {
	source := cpsScopeSchedulerAccount()
	svc := ticketTestService(t, config.OpenAICodexTicketConfig{Enabled: true, Models: []string{"gpt-6-astra"}, FailClosed: true}, nil)
	require.Equal(t, "chat-alias", resolveOpenAIAccountUpstreamModelForRequest(source, "chat-alias", false))
	require.False(t, svc.openAICodexTicketBlocksAccountContext(context.Background(), source, "gpt-6-astra"))
	scoped := openAICPSAccountForContext(cpsScopeImageContext(), source)
	assertCPSScopeIsolated(t, source, scoped)
	require.Equal(t, "chat-alias", resolveOpenAIAccountUpstreamModelForRequest(scoped, "chat-alias", false))
	require.Equal(t, "chat-alias", svc.openAICodexTicketOutboundModel(scoped, "chat-alias", false))
	require.False(t, svc.openAICodexTicketBlocksAccountContext(cpsScopeImageContext(), scoped, "gpt-6-astra"))
	source.Extra[OpenAICPSTicketEnabledExtraKey] = true
	require.True(t, svc.openAICodexTicketBlocksAccountContext(cpsScopeImageContext(), scoped, "gpt-6-astra"))
	chat := WithOpenAICPSRequestScope(context.Background(), []byte(`{"model":"chat-alias","tools":[{"type":"namespace","name":"image_gen"}],"tool_choice":"auto"}`))
	require.Same(t, source, openAICPSAccountForContext(chat, source))
}

func TestOpenAICPSScopeAccountAliasToImageModelKeepsRawModel(t *testing.T) {
	source := cpsScopeSchedulerAccount()
	source.Credentials["model_mapping"] = map[string]any{"draw-alias": "gpt-image-2"}
	ctx := WithOpenAICPSRequestScope(context.Background(), []byte(`{"model":"draw-alias","input":"draw a cat"}`))
	scoped := openAICPSAccountForContext(ctx, source)
	assertCPSScopeIsolated(t, source, scoped)
	require.Equal(t, "draw-alias", resolveOpenAIAccountUpstreamModelForRequest(scoped, "draw-alias", false))
	svc := &OpenAIGatewayService{accountRepo: schedulerTestOpenAIAccountRepo{accounts: []Account{*source}}}
	listed, err := svc.listSchedulableAccounts(ctx, nil, PlatformOpenAI)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assertCPSScopeIsolated(t, source, &listed[0])
}

func TestOpenAICPSScopePreservesConfiguredAndSelectedProxy(t *testing.T) {
	for _, random := range []bool{false, true} {
		source := cpsScopeSchedulerAccount()
		proxyID := int64(17)
		source.ProxyID, source.Proxy = &proxyID, &Proxy{ID: proxyID, Protocol: "http", Host: "egress.invalid", Port: 8080}
		if random {
			source.Extra[ProxyModeExtraKey] = ProxyModeRandom
		}
		scoped := openAICPSAccountForContext(cpsScopeImageContext(), source)
		assertCPSScopeIsolated(t, source, scoped)
		require.Equal(t, source.ProxyID, scoped.ProxyID)
		require.Same(t, source.Proxy, scoped.Proxy)
		require.Equal(t, random, scoped.IsRandomProxy())
		latest := cloneOpenAICodexTicketAccount(source)
		if random {
			latest.ProxyID, latest.Proxy = nil, nil
		}
		svc := &OpenAIGatewayService{accountRepo: &turnAdmissionRepo{account: latest}}
		got, err := svc.latestOpenAITurnAccount(context.Background(), nil, scoped)
		require.NoError(t, err)
		require.Equal(t, scoped.ProxyID, got.ProxyID)
		require.Same(t, scoped.Proxy, got.Proxy)
	}
}

func TestOpenAICPSScopeSurvivesAuthoritativeRefreshWithoutChangingFingerprint(t *testing.T) {
	for _, scopedSelection := range []bool{false, true} {
		source := cpsScopeSchedulerAccount()
		selected := source
		if scopedSelection {
			selected = openAICPSAccountForContext(cpsScopeImageContext(), source)
		}
		ctx := context.Background()
		if !scopedSelection {
			ctx = cpsScopeImageContext()
		}
		svc := &OpenAIGatewayService{accountRepo: &turnAdmissionRepo{account: source}}
		latest, err := svc.admitOpenAITurn(ctx, nil, selected, "gpt-6-astra")
		require.NoError(t, err)
		assertCPSScopeIsolated(t, source, latest)
		require.Equal(t, openAITurnRouteFingerprint(selected), openAITurnRouteFingerprint(latest))
	}
}

type cpsScopeSnapshotCache struct {
	openAISnapshotCacheStub
	batchCalls int
}

func (c *cpsScopeSnapshotCache) GetAccounts(_ context.Context, ids []int64) (map[int64]*Account, error) {
	c.batchCalls++
	out := make(map[int64]*Account, len(ids))
	for _, id := range ids {
		out[id] = c.accountsByID[id]
	}
	return out, nil
}

func cpsScopeSnapshotService(source *Account) (*OpenAIGatewayService, *cpsScopeSnapshotCache) {
	cache := &cpsScopeSnapshotCache{openAISnapshotCacheStub: openAISnapshotCacheStub{
		snapshotAccounts: []*Account{source}, accountsByID: map[int64]*Account{source.ID: source},
	}}
	svc := &OpenAIGatewayService{schedulerSnapshot: &SchedulerSnapshotService{cache: cache}}
	return svc, cache
}

func TestOpenAICPSScopeSchedulingReadsNeverPolluteCachedAccount(t *testing.T) {
	source := cpsScopeSchedulerAccount()
	svc, _ := cpsScopeSnapshotService(source)
	ctx := cpsScopeImageContext()
	listed, err := svc.listSchedulableAccounts(ctx, nil, PlatformOpenAI)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assertCPSScopeIsolated(t, source, &listed[0])
	loaded, err := svc.getSchedulableAccount(ctx, source.ID)
	require.NoError(t, err)
	assertCPSScopeIsolated(t, source, loaded)
	fresh := svc.resolveFreshSchedulableOpenAIAccountBeforeProfit(ctx, source, nil, PlatformOpenAI, "chat-alias", false, "")
	require.NotNil(t, fresh)
	assertCPSScopeIsolated(t, source, fresh)
	hydrated, err := svc.hydrateSelectedAccount(ctx, source)
	require.NoError(t, err)
	assertCPSScopeIsolated(t, source, hydrated)
	loadedChat, err := svc.getSchedulableAccount(context.Background(), source.ID)
	require.NoError(t, err)
	require.Equal(t, source.Extra, loadedChat.Extra)
	require.True(t, loadedChat.IsOpenAICPSModeEnabled())
}

func TestOpenAICPSScopeRecheckCarriesSelectionFlag(t *testing.T) {
	source := cpsScopeSchedulerAccount()
	svc, _ := cpsScopeSnapshotService(source)
	svc.accountRepo = schedulerTestOpenAIAccountRepo{accounts: []Account{*source}}
	selected := openAICPSAccountForContext(cpsScopeImageContext(), source)
	fresh := svc.resolveFreshSchedulableOpenAIAccountBeforeProfit(context.Background(), selected, nil, PlatformOpenAI, "chat-alias", false, "")
	require.NotNil(t, fresh)
	assertCPSScopeIsolated(t, source, fresh)
	latest := svc.recheckSelectedOpenAIAccountFromDBBeforeProfit(context.Background(), selected, nil, PlatformOpenAI, "chat-alias", false, "")
	require.NotNil(t, latest)
	assertCPSScopeIsolated(t, source, latest)
}

func TestOpenAICPSScopeTicketCandidateAndMetadataHydration(t *testing.T) {
	source := cpsScopeSchedulerAccount()
	svc, cache := cpsScopeSnapshotService(source)
	svc.cfg = &config.Config{Gateway: config.GatewayConfig{OpenAICodexTicket: config.OpenAICodexTicketConfig{
		Enabled: true, Models: []string{"gpt-6-astra"}, FailClosed: true,
	}}}
	ctx := cpsScopeImageContext()
	accounts, err := svc.listSchedulableAccountsForRequest(ctx, nil, PlatformOpenAI, "chat-alias", false, nil)
	require.NoError(t, err)
	require.Len(t, accounts, 1)
	require.Zero(t, cache.batchCalls, "CPS with borrowing disabled does not require ticket metadata hydration")
	assertCPSScopeIsolated(t, source, &accounts[0])
	metadata := *source
	metadata.Credentials = nil
	metadata = *openAICPSAccountForContext(ctx, &metadata)
	full := svc.codexTicketSchedulingAccount(context.Background(), &metadata)
	require.NotNil(t, full)
	assertCPSScopeIsolated(t, source, full)
	require.Equal(t, source.GetCredential("access_token"), full.GetCredential("access_token"))
}
