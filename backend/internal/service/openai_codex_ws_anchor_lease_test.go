package service

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

type astraPinnedWSValidatorStub struct {
	HTTPUpstream
	routes   []AstraPinnedRoute
	err      error
	required bool
}

func (v *astraPinnedWSValidatorStub) ValidateAstraGatewayPinnedRoute(ctx context.Context, route AstraPinnedRoute) error {
	v.required = AstraBorrowingRequiredFromContext(ctx)
	v.routes = append(v.routes, route)
	return v.err
}

func TestCodexWSAnchorPrewarmRetainsRequiredLeaseAfterPolicyDisable(t *testing.T) {
	s, account := anchorTestService()
	validator := &astraPinnedWSValidatorStub{err: ErrAstraProxyLeaseChanged}
	s.httpUpstream = validator
	anchor := &codexWSAnchorTurn{cookie: "old-cookie", proxyURL: "http://old-proxy.invalid"}
	s.cfg.Gateway.CodexGatewayPin.RotateNodes = false
	err := s.validateAstraWSHandshakeRoute(context.Background(), account.ID, anchor, true)
	require.ErrorIs(t, err, ErrAstraProxyLeaseChanged)
	require.True(t, validator.required, "background prewarm cannot drop the original borrowing requirement")
	require.Len(t, validator.routes, 1)
	require.NoError(t, s.validateAstraWSHandshakeRoute(t.Context(), account.ID, &codexWSAnchorTurn{}, true))
	require.ErrorIs(t, s.validateAstraWSHandshakeRoute(t.Context(), account.ID, anchor, false), ErrAstraProxyLeaseChanged)
	require.Len(t, validator.routes, 2, "旧非轮换借票握手也必须校验来源资格")
}

func TestCodexWSAnchorRetainsCookieAndValidatesPinnedContinuation(t *testing.T) {
	s, account := anchorTestService()
	s.cfg.Gateway.CodexGatewayPin.RotateNodes = true
	validator := &astraPinnedWSValidatorStub{}
	s.httpUpstream = validator
	t.Cleanup(s.getOpenAIWSConnPool().Close)
	c := anchorTestContext(1, "leased-session")
	ctx, finish, err := s.prepareCodexWSAnchor(t.Context(), c, account, []byte(`{"model":"gpt-6-astra"}`))
	require.NoError(t, err)
	anchor := codexWSAnchorFromContext(ctx)
	anchor.cookie, anchor.connID, anchor.proxyURL, anchor.qualified = "pinned-cookie", "pinned-conn", "http://pinned.invalid:8080", true
	finish(&OpenAIForwardResult{ResponseID: "resp_seed", UpstreamResponseModel: "gpt-6-astra"}, nil)
	ctx, finish, err = s.prepareCodexWSAnchor(t.Context(), c, account, []byte(`{"model":"gpt-6-astra","previous_response_id":"resp_seed"}`))
	require.NoError(t, err)
	anchor = codexWSAnchorFromContext(ctx)
	require.Equal(t, "pinned-cookie", anchor.cookie)
	require.NoError(t, s.validateAstraPinnedWSRoute(ctx, account.ID, anchor))
	require.Equal(t, []AstraPinnedRoute{{AccountID: account.ID, Cookie: "pinned-cookie", ProxyURL: "http://pinned.invalid:8080"}}, validator.routes)
	validator.err = ErrAstraProxyLeaseChanged
	err = s.validateAstraPinnedWSRoute(ctx, account.ID, anchor)
	require.ErrorIs(t, err, ErrAstraProxyLeaseChanged)
	require.Empty(t, s.codexWSAnchors.entries)
	require.Equal(t, "pinned-conn", anchor.connID, "a failed continuation cannot be converted into a fresh dial")
	finish(nil, err)
}

func TestCodexWSAnchorLeaseValidationSkipsDonorsAndFirstTurns(t *testing.T) {
	s, account := anchorTestService()
	s.cfg.Gateway.CodexGatewayPin.RotateNodes = true
	validator := &astraPinnedWSValidatorStub{err: ErrAstraProxyLeaseChanged}
	s.httpUpstream = validator
	for _, anchor := range []*codexWSAnchorTurn{nil, {connID: "source-conn"}, {cookie: "first-turn"}} {
		require.NoError(t, s.validateAstraPinnedWSRoute(t.Context(), account.ID, anchor))
	}
	s.cfg.Gateway.CodexGatewayPin.RotateNodes = false
	require.ErrorIs(t, s.validateAstraPinnedWSRoute(t.Context(), account.ID, &codexWSAnchorTurn{connID: "legacy", cookie: "legacy-cookie"}), ErrAstraProxyLeaseChanged)
	require.Len(t, validator.routes, 1)
}

type astraWSEgressDialer struct {
	bypass bool
	proxy  string
}

func (d *astraWSEgressDialer) Dial(ctx context.Context, _ string, _ http.Header, proxy string) (openAIWSClientConn, int, http.Header, error) {
	d.bypass, d.proxy = RegionalEgressBypassFromContext(ctx), proxy
	return nil, 0, nil, errors.New("synthetic stop before network")
}

func TestCodexWSAnchorDirectLeaseSurvivesPoolCloneAndDial(t *testing.T) {
	s, account := anchorTestService()
	s.cfg.Gateway.CodexGatewayPin.Enabled = true
	s.cfg.Gateway.CodexGatewayPin.RotateNodes = true
	s.cfg.Gateway.CodexGatewayPin.IPAffinity = true
	request := openAIWSAcquireRequest{Account: account, ProxyURL: "http://target.invalid:80"}
	s.applyAstraWSBorrowedEgress(t.Context(), &codexWSAnchorTurn{cookie: "source-cookie"}, &request)
	require.Empty(t, request.ProxyURL)
	require.True(t, request.ExplicitDirectEgress)
	prewarm := cloneOpenAIWSAcquireRequest(request)
	regional := prewarm
	regional.ExplicitDirectEgress = false
	require.NotEqual(t, normalizeOpenAIWSTransportCompatibility(regional), normalizeOpenAIWSTransportCompatibility(prewarm))
	dialer := &astraWSEgressDialer{}
	pool := &openAIWSConnPool{clientDialer: dialer}
	_, _, _, err := pool.dialWithAccountTransport(context.Background(), prewarm, http.Header{})
	require.ErrorContains(t, err, "synthetic stop")
	require.True(t, dialer.bypass, "background prewarm must retain explicit direct egress without the original context")
	require.Empty(t, dialer.proxy)
}

func TestCodexWSAnchorBorrowedEgressLeavesOrdinaryRoutesUnchanged(t *testing.T) {
	s, account := anchorTestService()
	s.cfg.Gateway.CodexGatewayPin.Enabled = true
	s.cfg.Gateway.CodexGatewayPin.RotateNodes = true
	s.cfg.Gateway.CodexGatewayPin.IPAffinity = true
	request := openAIWSAcquireRequest{Account: account, ProxyURL: "http://target.invalid:80"}
	s.applyAstraWSBorrowedEgress(t.Context(), &codexWSAnchorTurn{}, &request)
	require.Equal(t, "http://target.invalid:80", request.ProxyURL, "donors have no borrowed Cookie")
	require.False(t, request.ExplicitDirectEgress)
	s.applyAstraWSBorrowedEgress(t.Context(), &codexWSAnchorTurn{cookie: "source-cookie", proxyURL: "http://source.invalid:80"}, &request)
	require.Equal(t, "http://source.invalid:80", request.ProxyURL)
	require.False(t, request.ExplicitDirectEgress)
	s.cfg.Gateway.CodexGatewayPin.RotateNodes = false
	s.applyAstraWSBorrowedEgress(t.Context(), &codexWSAnchorTurn{cookie: "source-cookie"}, &request)
	require.Equal(t, "http://source.invalid:80", request.ProxyURL)
}
