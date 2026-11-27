package service

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreamroute"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/sjson"
)

type cpsWSRecordingDialer struct {
	proxy, target string
	headers       http.Header
	ctx           context.Context
	profile       *tlsfingerprint.Profile
}

func (d *cpsWSRecordingDialer) Dial(ctx context.Context, target string, header http.Header, proxy string) (openAIWSClientConn, int, http.Header, error) {
	d.proxy, d.target, d.headers, d.ctx = proxy, target, header.Clone(), ctx
	return newStagedPassthroughConn(), http.StatusSwitchingProtocols, http.Header{}, nil
}

func (d *cpsWSRecordingDialer) DialWithTLS(ctx context.Context, target string, header http.Header, proxy string, profile *tlsfingerprint.Profile) (openAIWSClientConn, int, http.Header, error) {
	d.profile = profile
	return d.Dial(ctx, target, header, proxy)
}

func TestOpenAICPSWSUsesExistingProxyTLSDialerAndAccountRouteContext(t *testing.T) {
	a := cpsWSAccount()
	a.Extra[OpenAICPSTLSStrategyExtraKey] = OpenAICPSTLSStrategyInherit
	cfg := &config.Config{}
	cfg.Gateway.TLSFingerprint.Enabled = true
	protection := NewAntiDegradeService(nil, &protectionSettingsRepoStub{value: string(AntiDegradeModeLegacy)})
	require.NoError(t, protection.PrepareNewAccountProtection(context.Background(), a))
	dialer := &cpsWSRecordingDialer{}
	s := &OpenAIGatewayService{cfg: cfg, openaiWSPassthroughDialer: dialer}
	conn, status, _, err := s.dialOpenAICPSWSAccountTransport(context.Background(), a, http.Header{"Authorization": {"Bearer opaque"}}, "http://fixed-exit:8888")
	require.NoError(t, err)
	defer conn.Close()
	require.Equal(t, http.StatusSwitchingProtocols, status)
	require.Equal(t, "http://fixed-exit:8888", dialer.proxy)
	require.Equal(t, "wss://chatgpt.com/backend-api/codex/responses", dialer.target)
	require.Equal(t, a.ID, upstreamroute.AccountIDFromContext(dialer.ctx))
	require.NotNil(t, dialer.profile)
	require.Equal(t, tlsfingerprint.BuiltinProfile("nodejs24").CacheKey(), dialer.profile.CacheKey())
	require.False(t, RegionalEgressBypassFromContext(dialer.ctx))
}

func TestOpenAICPSWSKeepsExplicitRandomProxyDirectFallback(t *testing.T) {
	a := cpsWSAccount()
	a.Extra[ProxyModeExtraKey] = ProxyModeRandom
	a.Extra["random_proxy_empty_pool_policy"] = RandomProxyEmptyPoolPolicyDirect
	a.randomProxyDirectResolved = true
	dialer := &cpsWSRecordingDialer{}
	s := &OpenAIGatewayService{cfg: &config.Config{}, openaiWSPassthroughDialer: dialer}
	conn, _, _, err := s.dialOpenAICPSWSAccountTransport(context.Background(), a, http.Header{}, "")
	require.NoError(t, err)
	defer conn.Close()
	require.Empty(t, dialer.proxy)
	require.True(t, RegionalEgressBypassFromContext(dialer.ctx))
}

func TestOpenAICPSWSExplicitCompatTLSIsIndependentOfGlobalFingerprintSwitch(t *testing.T) {
	a := cpsWSAccount()
	a.Extra[OpenAICPSTLSStrategyExtraKey] = "compat"
	dialer := &cpsWSRecordingDialer{}
	s := &OpenAIGatewayService{cfg: &config.Config{}, openaiWSPassthroughDialer: dialer}
	conn, _, _, err := s.dialOpenAICPSWSAccountTransport(withOpenAICPSBypass(t.Context()), a, http.Header{}, "http://account-exit:8080")
	require.NoError(t, err)
	defer conn.Close()
	require.NotNil(t, dialer.profile)
	require.Equal(t, tlsfingerprint.CPSCompatibilityProfile("ws").CacheKey(), dialer.profile.CacheKey())
	require.Equal(t, "http://account-exit:8080", dialer.proxy)
}

func TestOpenAICPSWSRejectsConfiguredBodyRewrites(t *testing.T) {
	r := &openAICPSWSTurnRuntime{service: &OpenAIGatewayService{}, ctx: context.Background(), account: cpsWSAccount(),
		hooks: &OpenAIWSIngressHooks{MaxReasoningEffort: "low"}}
	frame := []byte(`{"type":"response.create","model":"gpt-5.1","reasoning":{"effort":"high"}}`)
	require.ErrorContains(t, r.checkRawPolicies(frame, "gpt-5.1"), "CPS raw mode conflicts")
	identity, err := openAICPSWSCreatePayload([]byte(`{"model":"gpt-5.1","unknown":{"a":1}}`))
	require.NoError(t, err)
	require.Contains(t, string(identity), `"unknown":{"a":1}`)
	require.Contains(t, string(identity), `"type":"response.create"`)
}

func TestOpenAICPSWSOnlyAstraBorrowsSourceRoute(t *testing.T) {
	for _, test := range []struct {
		model   string
		tickets bool
	}{
		{"gpt-5.5", true}, {"gpt-6-astra", false}, {"", true},
	} {
		t.Run(test.model, func(t *testing.T) {
			account := cpsWSAccount()
			account.Extra[OpenAICPSTicketEnabledExtraKey] = test.tickets
			account.Proxy = &Proxy{ID: 3, Protocol: "http", Host: "account-exit", Port: 8888}
			account.ProxyID = &account.Proxy.ID
			unexpected := errors.New("non-Astra request must not call borrowed route provider")
			svc := &OpenAIGatewayService{httpUpstream: &cpsWSRoutePinner{err: unexpected}}
			headers := http.Header{"Cookie": {"own=same"}}
			proxy, anchor, release, err := svc.pinOpenAICPSWSRoute(t.Context(), account, headers, nil, test.model)
			require.NoError(t, err)
			require.Equal(t, "http://account-exit:8888", proxy)
			require.Nil(t, anchor)
			require.Nil(t, release)
			require.Equal(t, "own=same", headers.Get("Cookie"))
			_, _, _, err = svc.pinOpenAICPSWSRoute(WithAstraBorrowingRequired(t.Context()), account, headers, nil, test.model)
			require.ErrorIs(t, err, ErrAstraProxyUnavailable)
		})
	}
}

func TestOpenAICPSWSCreateUsesSharedCodexContractAndStreamingSemantics(t *testing.T) {
	raw := []byte(`{"type":"response.create","model":"gpt-5.5","input":"draw a cat","max_output_tokens":10,"temperature":0.5,"prompt_cache_retention":"24h","tools":[{"type":"image_generation","model":"gpt-image-2","size":"1024x1024"}],"unknown":{"same":true}}`)
	normalized, err := normalizeOpenAICPSBody(raw)
	require.NoError(t, err)
	wsPayload, err := openAICPSWSCreatePayload(raw)
	require.NoError(t, err)
	expectedWS, err := sjson.SetBytes(normalized, "stream", true)
	require.NoError(t, err)
	require.Equal(t, expectedWS, wsPayload)
	for _, stream := range []string{"false", "null", `"true"`, "1"} {
		_, err = openAICPSWSCreatePayload([]byte(`{"type":"response.create","model":"gpt-5.5","stream":` + stream + `}`))
		require.ErrorContains(t, err, "require stream=true")
	}
}
