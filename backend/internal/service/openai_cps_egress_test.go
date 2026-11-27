package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreamroute"
	"github.com/stretchr/testify/require"
)

type cpsHTTPExit struct {
	HTTPUpstream
	proxies   []string
	bodies    [][]byte
	profile   *tlsfingerprint.Profile
	failFirst bool
}

func (u *cpsHTTPExit) Do(req *http.Request, proxy string, _ int64, _ int) (*http.Response, error) {
	u.proxies = append(u.proxies, proxy)
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	u.bodies = append(u.bodies, body)
	if u.failFirst && len(u.proxies) == 1 {
		if trace := httptrace.ContextClientTrace(req.Context()); trace != nil && trace.GetConn != nil {
			trace.GetConn(req.URL.Host)
		}
		return nil, errors.New("connection refused")
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(cpsHTTPStream))}, nil
}

func (u *cpsHTTPExit) DoWithTLS(req *http.Request, proxy string, id int64, n int, profile *tlsfingerprint.Profile) (*http.Response, error) {
	u.profile = profile
	return u.Do(req, proxy, id, n)
}

func TestOpenAICPSHTTPKeepsFixedProxyAndConfiguredTLS(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":true}`)
	s, _, a, c, _ := cpsHTTPFixture(t, body, "")
	exit := &cpsHTTPExit{}
	s.httpUpstream = exit
	id := int64(7)
	a.ProxyID = &id
	a.Proxy = &Proxy{ID: id, Protocol: "http", Host: "fixed-egress", Port: 8899}
	protection := NewAntiDegradeService(nil, &protectionSettingsRepoStub{value: string(AntiDegradeModeLegacy)})
	require.NoError(t, protection.PrepareNewAccountProtection(context.Background(), a))
	s.cfg.Gateway.TLSFingerprint.Enabled = true
	_, err := s.Forward(context.Background(), c, a, body)
	require.NoError(t, err)
	require.Equal(t, []string{a.Proxy.URL()}, exit.proxies)
	require.NotNil(t, exit.profile)
}

func TestOpenAICPSHTTPExplicitCompatTLSOverridesOnlyCPSRequests(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		body := []byte(`{"model":"gpt-5.5","stream":true}`)
		s, _, a, c, _ := cpsHTTPFixture(t, body, "")
		a.Extra[OpenAICPSEnabledExtraKey] = enabled
		a.Extra[OpenAICPSTLSStrategyExtraKey] = "compat"
		s.cfg.Gateway.TLSFingerprint.Enabled = false
		exit := &cpsHTTPExit{}
		s.httpUpstream = exit
		req, err := s.buildOpenAICPSRequest(t.Context(), c, a, body, "token")
		require.NoError(t, err)
		_, err = s.sendOpenAICPS(req, a)
		require.NoError(t, err)
		if enabled {
			require.NotNil(t, exit.profile)
			require.Equal(t, tlsfingerprint.CPSCompatibilityProfile("http").CacheKey(), exit.profile.CacheKey())
		} else {
			require.Nil(t, exit.profile)
		}
	}
}

func TestOpenAICPSHTTPReusesExistingUnsentProxyFallback(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":true,"unknown":"untouched"}`)
	s, _, a, c, _ := cpsHTTPFixture(t, body, "")
	exit := &cpsHTTPExit{failFirst: true}
	s.httpUpstream = exit
	id := int64(9)
	a.ProxyID = &id
	a.Proxy = &Proxy{ID: id, Protocol: "http", Host: "failed-egress", Port: 8899, FallbackMode: FallbackModeDirect}
	_, err := s.Forward(context.Background(), c, a, body)
	require.NoError(t, err)
	require.Equal(t, []string{a.Proxy.URL(), ""}, exit.proxies)
	require.Len(t, exit.bodies, 2)
	require.Equal(t, exit.bodies[0], exit.bodies[1])
}

func TestOpenAICPSHTTPKeepsRandomProxyAndRegionalAttribution(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":true}`)
	s, _, a, c, _ := cpsHTTPFixture(t, body, "")
	exit := &cpsHTTPExit{}
	s.httpUpstream = exit
	id := int64(12)
	a.ProxyID = &id
	a.Proxy = &Proxy{ID: id, Protocol: "socks5", Host: "selected-pool-egress", Port: 1080}
	a.Extra[ProxyModeExtraKey] = ProxyModeRandom
	r, err := s.buildOpenAICPSRequest(context.Background(), c, a, body, "fixture-token")
	require.NoError(t, err)
	r = withAccountRegionalEgress(r, a)
	require.Equal(t, a.ID, upstreamroute.AccountIDFromContext(r.Context()))
	_, err = s.sendOpenAICPS(r, a)
	require.NoError(t, err)
	require.Equal(t, []string{a.Proxy.URL()}, exit.proxies)
}

func TestOpenAICPSHTTPUncertainSendIsNotAccountFailover(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":true}`)
	s, _, a, c, _ := cpsHTTPFixture(t, body, "")
	upstream := &cpsHTTPSentError{}
	s.httpUpstream = upstream
	_, err := s.Forward(context.Background(), c, a, body)
	require.ErrorContains(t, err, "uncertain")
	var failover *UpstreamFailoverError
	require.NotErrorAs(t, err, &failover)
	require.Equal(t, 1, upstream.calls, "uncertain requests must not be replayed")
	require.NotNil(t, upstream.profile)
	require.Equal(t, tlsfingerprint.CPSCompatibilityProfile("http").CacheKey(), upstream.profile.CacheKey())
}

type cpsHTTPSentError struct {
	calls   int
	profile *tlsfingerprint.Profile
}

func (u *cpsHTTPSentError) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.calls++
	trace := httptrace.ContextClientTrace(req.Context())
	trace.GotConn(httptrace.GotConnInfo{})
	return nil, errors.New("connection reset after write")
}

func (u *cpsHTTPSentError) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, profile *tlsfingerprint.Profile) (*http.Response, error) {
	u.profile = profile
	return u.Do(req, proxy, id, concurrency)
}
