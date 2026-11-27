package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAICPSContinuationScopesAndTenantIsolation(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","store":false}`)
	s, _, a, c, _ := cpsHTTPFixture(t, body, cpsHTTPStream)
	SetOpenAIHTTPResponseOwner(c, 1, 2)
	s.bindOpenAICPSContinuation(t.Context(), c, a, body, "resp_local", "ws_1")
	binding, err := s.openAICPSContinuationFor(c, a, []byte(`{"previous_response_id":"resp_local"}`))
	require.NoError(t, err)
	require.Equal(t, "connection_local", binding.scope)
	SetOpenAIHTTPResponseOwner(c, 3, 4)
	_, err = s.openAICPSContinuationFor(c, a, []byte(`{"previous_response_id":"resp_local"}`))
	require.ErrorContains(t, err, "unavailable")
	SetOpenAIHTTPResponseOwner(c, 1, 2)
	s.expireOpenAICPSConnection("ws_1")
	_, err = s.openAICPSContinuationFor(c, a, []byte(`{"previous_response_id":"resp_local"}`))
	require.ErrorContains(t, err, "not persisted")
	s.bindOpenAICPSContinuation(t.Context(), c, a, []byte(`{"store":true}`), "resp_persisted", "")
	binding, err = s.openAICPSContinuationFor(c, a, []byte(`{"previous_response_id":"resp_persisted"}`))
	require.NoError(t, err)
	require.Equal(t, "persisted", binding.scope)
	a.Extra[OpenAICPSTLSStrategyExtraKey] = "compat"
	_, err = s.openAICPSContinuationFor(c, a, []byte(`{"previous_response_id":"resp_persisted"}`))
	require.ErrorContains(t, err, "route changed")
}

type cpsHTTPWSStagedConn struct {
	*stagedPassthroughConn
	sent chan []byte
}

func (c *cpsHTTPWSStagedConn) WriteJSON(ctx context.Context, value any) error {
	var payload []byte
	var err error
	if raw, ok := value.(json.RawMessage); ok {
		payload = append([]byte(nil), raw...)
	} else {
		payload, err = json.Marshal(value)
	}
	if err != nil {
		return err
	}
	select {
	case c.sent <- payload:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestOpenAICPSHTTPUsesPooledWSAndBindsConnectionLocalContinuation(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","input":"hello","stream":false}`)
	s, u, a, c, w := cpsHTTPFixture(t, body, "")
	s.cfg = cpsWSService(newStagedPassthroughConn()).cfg
	a.Concurrency = 2
	a.Extra["openai_oauth_responses_websockets_v2_mode"] = OpenAIWSIngressModeCtxPool
	conn := &cpsHTTPWSStagedConn{newStagedPassthroughConn(), make(chan []byte, 1)}
	pool := s.getOpenAIWSConnPool()
	defer pool.Close()
	pool.setClientDialerForTest(&cpsStagedPassthroughDialer{stagedPassthroughDialer: stagedPassthroughDialer{conn: conn}})
	go func() {
		select {
		case <-conn.sent:
			conn.Send(`{"type":"response.completed","response":` + cpsHTTPFinal + `}`)
		case <-t.Context().Done():
		}
	}()
	result, err := s.Forward(t.Context(), c, a, body)
	require.NoError(t, err)
	require.Equal(t, cpsHTTPFinal, w.Body.String())
	require.Empty(t, u.requests)
	binding, err := s.openAICPSContinuationFor(c, a, []byte(`{"previous_response_id":"resp_cps_http"}`))
	require.NoError(t, err)
	require.Equal(t, "connection_local", binding.scope)
	require.NotEmpty(t, binding.connection)
	require.Equal(t, 8, result.Usage.InputTokens)
}

func TestOpenAICPSHTTPWSDisconnectAfterSendDoesNotReplayOverHTTP(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","input":"hello","stream":true}`)
	s, u, a, c, _ := cpsHTTPFixture(t, body, "")
	s.cfg = cpsWSService(newStagedPassthroughConn()).cfg
	a.Concurrency = 2
	a.Extra["openai_oauth_responses_websockets_v2_mode"] = OpenAIWSIngressModeCtxPool
	conn := &cpsHTTPWSStagedConn{newStagedPassthroughConn(), make(chan []byte, 1)}
	pool := s.getOpenAIWSConnPool()
	defer pool.Close()
	pool.setClientDialerForTest(&cpsStagedPassthroughDialer{stagedPassthroughDialer: stagedPassthroughDialer{conn: conn}})
	go func() {
		select {
		case <-conn.sent:
			conn.Fail(io.EOF)
		case <-t.Context().Done():
		}
	}()
	_, err := s.Forward(t.Context(), c, a, body)
	require.Error(t, err)
	require.Empty(t, u.requests)
	var retry *UpstreamFailoverError
	require.False(t, errors.As(err, &retry))
}

func TestOpenAICPSOriginBreakerHalfOpenAndSessionIsolation(t *testing.T) {
	r := (&OpenAIGatewayService{}).cpsRuntime()
	now := time.Now()
	for i := 0; i < 3; i++ {
		permit := r.acquireColdOpening("origin", now)
		require.NotNil(t, permit)
		permit.finish(now, false, false)
	}
	require.Nil(t, r.acquireColdOpening("origin", now))
	require.NotNil(t, r.acquireColdOpening("other", now))
	probe := r.acquireColdOpening("origin", now.Add(31*time.Second))
	require.NotNil(t, probe)
	require.Nil(t, r.acquireColdOpening("origin", now.Add(31*time.Second)))
	probe.finish(now.Add(31*time.Second), true, false)
	require.NotNil(t, r.acquireColdOpening("origin", now.Add(31*time.Second)))
	r.pinSessionHTTP("one")
	require.True(t, r.sessionUsesHTTP("one", now))
	require.False(t, r.sessionUsesHTTP("two", now))
	for i := 0; i < 5; i++ {
		r.recordSessionWSFailure("budget")
		require.False(t, r.sessionUsesHTTP("budget", now))
	}
	r.recordSessionWSFailure("budget")
	require.True(t, r.sessionUsesHTTP("budget", now))
}

type cpsContinuationCacheStub struct {
	GatewayCache
	values map[string][]byte
}

func (c *cpsContinuationCacheStub) SetOpenAICPSContinuation(_ context.Context, key string, value []byte, _ time.Duration) error {
	c.values[key] = append([]byte(nil), value...)
	return nil
}
func (c *cpsContinuationCacheStub) GetOpenAICPSContinuation(_ context.Context, key string) ([]byte, error) {
	return c.values[key], nil
}

func TestOpenAICPSContinuationCacheRestoresPersistedButNotForeignConnections(t *testing.T) {
	cache := &cpsContinuationCacheStub{values: make(map[string][]byte)}
	s := &OpenAIGatewayService{cache: cache}
	s.cacheOpenAICPSContinuation(t.Context(), "key", openAICPSContinuation{accountID: 7, scope: "persisted", expires: time.Now().Add(time.Hour)})
	restarted := &OpenAIGatewayService{cache: cache}
	value, ok := restarted.loadOpenAICPSContinuation(nil, "key")
	require.True(t, ok)
	require.Equal(t, "persisted", value.scope)
	cached := openAICPSCachedContinuation{AccountID: 7, Connection: "old", Scope: "connection_local", Expires: time.Now().Add(time.Hour), Process: "other-process"}
	cache.values["other"], _ = json.Marshal(cached)
	value, ok = restarted.loadOpenAICPSContinuation(nil, "other")
	require.True(t, ok)
	require.Equal(t, "replay_required", value.scope)
}

func TestOpenAICPSAccountMetadataScopesIdentityWithoutTouchingTools(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	input := []byte(`{"model":"gpt-5.5","client_metadata":{"access_token":"downstream","installation_id":"foreign","custom":"keep"},"input":[{"type":"reasoning","encrypted_content":"opaque"}],"tools":[{"parameters":{"token":"schema"}}]}`)
	body, err := s.scopeOpenAICPSBody(c, a, input)
	require.NoError(t, err)
	require.False(t, gjson.GetBytes(body, "client_metadata.access_token").Exists())
	require.Equal(t, openAICPSInstallationID(a), gjson.GetBytes(body, "client_metadata.installation_id").String())
	require.Equal(t, "keep", gjson.GetBytes(body, "client_metadata.custom").String())
	require.Equal(t, "opaque", gjson.GetBytes(body, "input.0.encrypted_content").String())
	require.Equal(t, "schema", gjson.GetBytes(body, "tools.0.parameters.token").String())
	metadata, ok := scopeOpenAICPSTurnMetadata(`{"cwd":"中文😀","installation_id":"foreign","future":1}`, openAICPSInstallationID(a), true)
	require.True(t, ok)
	require.NotContains(t, metadata, "中文")
	require.True(t, gjson.Valid(metadata))
	require.Equal(t, "中文😀", gjson.Get(metadata, "cwd").String())
}

func TestOpenAICPSConfiguredRetriesNeverReplayPOST(t *testing.T) {
	req, err := http.NewRequestWithContext(withOpenAICPSBypass(t.Context()), http.MethodPost, "https://chatgpt.com/backend-api/codex/responses", bytes.NewReader([]byte(`{}`)))
	require.NoError(t, err)
	retryCtx := context.WithValue(req.Context(), upstreamErrorRetryContextKey{}, &upstreamErrorRetryState{clientCtx: t.Context(), policy: compileUpstreamErrorRetryPolicy(UpstreamErrorRetrySettings{Enabled: true, MaxRetries: 2, DelayMS: 1, Errors: "503"})})
	req = req.WithContext(retryCtx)
	var calls atomic.Int32
	response, err := DoWithConfiguredUpstreamRetry(req, func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"retry"}}`))}, nil
	})
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, int32(1), calls.Load())
}

type cpsOpeningDialer struct {
	openAIWSClientDialer
	ready chan struct{}
	conn  openAIWSClientConn
	calls atomic.Int32
}

func (d *cpsOpeningDialer) DialWithTLS(ctx context.Context, endpoint string, headers http.Header, proxy string, _ *tlsfingerprint.Profile) (openAIWSClientConn, int, http.Header, error) {
	return d.Dial(ctx, endpoint, headers, proxy)
}

func (d *cpsOpeningDialer) Dial(ctx context.Context, _ string, _ http.Header, _ string) (openAIWSClientConn, int, http.Header, error) {
	d.calls.Add(1)
	select {
	case <-d.ready:
		return d.conn, 101, http.Header{}, nil
	case <-ctx.Done():
		return nil, 0, nil, ctx.Err()
	}
}

func TestOpenAICPSOpeningBudgetContinuesPreconnectWithoutPayload(t *testing.T) {
	s := cpsWSService(newStagedPassthroughConn())
	pool := s.getOpenAIWSConnPool()
	defer pool.Close()
	dialer := &cpsOpeningDialer{ready: make(chan struct{}), conn: newStagedPassthroughConn()}
	pool.setClientDialerForTest(dialer)
	req := openAIWSAcquireRequest{Account: cpsWSAccount(), WSURL: "wss://chatgpt.com/backend-api/codex/responses", Headers: http.Header{}, AnchorScope: "cps_test"}
	start := time.Now()
	lease, missed, err := s.acquireOpenAICPSLease(withOpenAICPSBypass(t.Context()), pool, req, true, true)
	require.NoError(t, err)
	require.Nil(t, lease)
	require.True(t, missed)
	require.Less(t, time.Since(start), 2*time.Second)
	close(dialer.ready)
	require.Eventually(t, func() bool { return pool.hasOpenAICPSHotConnection(req) }, 2*time.Second, 10*time.Millisecond)
	require.Equal(t, int32(1), dialer.calls.Load())
	require.Empty(t, dialer.conn.(*stagedPassthroughConn).writes)
}

func TestOpenAICPSRequiredContinuationNeverUsesLargeHTTPFallback(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	_, _, used, err := s.prepareOpenAICPSHTTPWS(t.Context(), c, a, make([]byte, openAICPSLargeWSBody), "token", openAICPSContinuation{scope: "connection_local", connection: "original"})
	require.Error(t, err)
	require.False(t, used)
	_, _, used, err = s.prepareOpenAICPSHTTPWS(t.Context(), c, a, make([]byte, openAICPSLargeWSBody), "token", openAICPSContinuation{})
	require.NoError(t, err)
	require.False(t, used)
}

func TestOpenAICPSPoolAdmissionFailureNeverFallsBackToStaleHTTPAccount(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","store":true}`)
	s, u, a, c, _ := cpsHTTPFixture(t, body, "")
	s.cfg = cpsWSService(newStagedPassthroughConn()).cfg
	a.Concurrency = 2
	a.Extra["openai_oauth_responses_websockets_v2_mode"] = OpenAIWSIngressModeCtxPool
	disabled := *a
	disabled.Status = StatusDisabled
	s.accountRepo = &turnAdmissionRepo{account: &disabled}
	_, _, used, err := s.prepareOpenAICPSHTTPWS(withOpenAICPSBypass(t.Context()), c, a, body, "token", openAICPSContinuation{})
	require.True(t, IsOpenAITurnAdmissionError(err))
	require.False(t, used)
	require.Empty(t, u.requests)
	defer s.getOpenAIWSConnPool().Close()
}
