package service

import (
	"context"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"io"
	"net/http"
	"testing"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
)

func TestOpenAICPSOpeningMissRemainsFailureAfterBackgroundSuccess(t *testing.T) {
	s := cpsWSService(newStagedPassthroughConn())
	pool := s.getOpenAIWSConnPool()
	defer pool.Close()
	dialer := &cpsOpeningDialer{ready: make(chan struct{}), conn: newStagedPassthroughConn()}
	pool.setClientDialerForTest(dialer)
	req := openAIWSAcquireRequest{Account: cpsWSAccount(), WSURL: "wss://chatgpt.com/backend-api/codex/responses", Headers: http.Header{}, AnchorScope: "cps_missed"}
	_, missed, err := s.acquireOpenAICPSLease(withOpenAICPSBypass(t.Context()), pool, req, true, true)
	require.NoError(t, err)
	require.True(t, missed)
	close(dialer.ready)
	require.Eventually(t, func() bool { return pool.hasOpenAICPSHotConnection(req) }, 2*time.Second, 10*time.Millisecond)
	r := s.cpsRuntime()
	r.mu.Lock()
	defer r.mu.Unlock()
	require.Len(t, r.breakers[req.WSURL].failures, 1, "late preconnect success must not erase the missed fast-path budget")
}

func (d *cpsRecoveryDialer) DialWithTLS(ctx context.Context, endpoint string, headers http.Header, proxy string, _ *tlsfingerprint.Profile) (openAIWSClientConn, int, http.Header, error) {
	return d.Dial(ctx, endpoint, headers, proxy)
}

type cpsRecoveryDialer struct {
	calls    int
	failures int
	status   int
	conn     *stagedPassthroughConn
}

func (d *cpsRecoveryDialer) Dial(context.Context, string, http.Header, string) (openAIWSClientConn, int, http.Header, error) {
	d.calls++
	if d.calls <= d.failures {
		return nil, d.status, http.Header{}, errors.New("temporary websocket opening failure")
	}
	return d.conn, 101, http.Header{}, nil
}

func TestOpenAICPSIngressRetriesUnsentOpeningOnSameAccount(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	d := &cpsRecoveryDialer{failures: 1, conn: newStagedPassthroughConn()}
	s.openaiWSPassthroughDialer = d
	frames, _, _, _, release, err := s.openOpenAICPSIngressTransport(withOpenAICPSBypass(t.Context()), c, a, "token", []byte(`{"type":"response.create","model":"gpt-5.5","store":true}`))
	if release != nil {
		defer release()
	}
	if frames != nil {
		defer frames.Close()
	}
	require.NoError(t, err)
	require.Equal(t, 2, d.calls)
	require.Empty(t, d.conn.writes, "opening recovery must not send a business payload")
}

func TestOpenAICPSOriginPermitRejectsStaleSuccessAndCancelledProbe(t *testing.T) {
	r := (&OpenAIGatewayService{}).cpsRuntime()
	now := time.Now()
	old := r.acquireColdOpening("origin", now)
	for i := 0; i < 3; i++ {
		r.acquireColdOpening("origin", now).finish(now, false, false)
	}
	old.finish(now, true, false)
	require.Nil(t, r.acquireColdOpening("origin", now))
	probe := r.acquireColdOpening("origin", now.Add(31*time.Second))
	require.NotNil(t, probe)
	probe.finish(now.Add(31*time.Second), false, true)
	next := r.acquireColdOpening("origin", now.Add(31*time.Second))
	require.NotNil(t, next)
	probe.finish(now.Add(31*time.Second), true, false)
	require.Nil(t, r.acquireColdOpening("origin", now.Add(31*time.Second)))
	next.finish(now.Add(31*time.Second), true, false)
	require.NotNil(t, r.acquireColdOpening("origin", now.Add(31*time.Second)))
}

func TestOpenAICPSIngressRecoveryFallbackKeepsRequiredTransportAndAuthRejection(t *testing.T) {
	for _, status := range []int{http.StatusUpgradeRequired, http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
			d := &cpsRecoveryDialer{failures: 10, status: status, conn: newStagedPassthroughConn()}
			s.openaiWSPassthroughDialer = d
			frames, _, _, _, _, err := s.openOpenAICPSIngressTransport(t.Context(), c, a, "token", []byte(`{"model":"gpt-5.5","store":true}`))
			require.Equal(t, 1, d.calls)
			if status == http.StatusUpgradeRequired {
				require.NoError(t, err)
				require.IsType(t, &openAICPSHTTPFrameConn{}, frames)
				frames.Close()
				_, _, _, _, _, err = s.openOpenAICPSIngressTransport(t.Context(), c, a, "token", []byte(`{"model":"gpt-5.5","store":false,"generate":false}`))
				require.Error(t, err)
			} else {
				require.Error(t, err)
				require.Nil(t, frames)
			}
		})
	}
}

func TestOpenAICPSIngressUsesThreadHTTPPinAndSuccessClearsBudget(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	c.Request.Header.Set("thread-id", "ide-thread")
	body := []byte(`{"model":"gpt-5.5","store":true}`)
	key := openAICPSSessionKey(c, a, c.Request.Header, body)
	for i := 0; i <= openAICPSWSMaxRetries; i++ {
		s.cpsRuntime().recordSessionWSFailure(key)
	}
	d := &cpsRecoveryDialer{conn: newStagedPassthroughConn()}
	s.openaiWSPassthroughDialer = d
	frames, _, _, _, _, err := s.openOpenAICPSIngressTransport(t.Context(), c, a, "token", body)
	require.NoError(t, err)
	require.IsType(t, &openAICPSHTTPFrameConn{}, frames)
	frames.Close()
	require.Zero(t, d.calls)
	c.Request.Header.Set("thread-id", "other-thread")
	frames, _, _, _, _, err = s.openOpenAICPSIngressTransport(t.Context(), c, a, "token", body)
	require.NoError(t, err)
	frames.Close()
	require.Equal(t, 1, d.calls)
	s.cpsRuntime().sessionWSSucceeded(key)
	require.False(t, s.cpsRuntime().sessionUsesHTTP(key, time.Now()))
}

func TestOpenAICPSNativeTransportFailureConsumesThreadBudgetWithoutReplay(t *testing.T) {
	upstream := newStagedPassthroughConn()
	s := cpsWSService(upstream)
	a := cpsWSAccount()
	body := `{"type":"response.create","model":"gpt-5.5","thread_id":"native-failed-thread"}`
	_, _, _, identity, _ := cpsHTTPFixture(t, nil, "")
	key := openAICPSSessionKey(identity, a, http.Header{}, []byte(body))
	for i := 0; i < openAICPSWSMaxRetries; i++ {
		s.cpsRuntime().recordSessionWSFailure(key)
	}
	server, done := startPassthroughLifecycleServer(t, t.Context(), s, a, nil)
	defer server.Close()
	client := dialPassthroughLifecycleClientWithPayload(t, server, body)
	defer client.CloseNow()
	requirePassthroughUpstreamWrite(t, upstream, 2*time.Second)
	upstream.Fail(io.EOF)
	select {
	case err := <-done:
		require.Error(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("native relay did not finish")
	}
	require.True(t, s.cpsRuntime().sessionUsesHTTP(key, time.Now()))
	require.Empty(t, upstream.writes)
}

func TestOpenAICPSOpeningRecoveryCancellationAndClose1009AreNotTransportFailures(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := &openAIWSDialError{Err: errors.New("network failure")}
	require.Equal(t, openAICPSWSStop, openAICPSOpeningRecovery(ctx, err))
	require.False(t, openAICPSPostSendTransportFailure(ctx, err))
	require.False(t, openAICPSPostSendTransportFailure(t.Context(), coderws.CloseError{Code: coderws.StatusMessageTooBig}))
}

func TestOpenAICPSHTTPPooledOpeningRetriesBeforeSending(t *testing.T) {
	s := cpsWSService(newStagedPassthroughConn())
	pool := s.getOpenAIWSConnPool()
	defer pool.Close()
	d := &cpsRecoveryDialer{failures: 1, conn: newStagedPassthroughConn()}
	pool.setClientDialerForTest(d)
	req := openAIWSAcquireRequest{Account: cpsWSAccount(), WSURL: "wss://chatgpt.com/backend-api/codex/responses", Headers: http.Header{}, AnchorScope: "recover_pooled"}
	lease, fallback, err := s.acquireOpenAICPSLeaseWithRecovery(withOpenAICPSBypass(t.Context()), pool, req, "ide", false, true)
	require.NoError(t, err)
	require.False(t, fallback)
	require.NotNil(t, lease)
	lease.Release()
	require.Equal(t, 2, d.calls)
	require.Empty(t, d.conn.writes)
}

func TestOpenAICPSSessionKeyMatchesNativeAndProjectedIDEHeaders(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	c.Request.Header.Set("session_id", "ide-session")
	headers, _, err := s.buildOpenAICPSWSHeaders(t.Context(), c, a, "token", []byte(`{"model":"gpt-5.5"}`))
	require.NoError(t, err)
	raw := openAICPSSessionKey(c, a, c.Request.Header, nil)
	require.NotEmpty(t, raw)
	require.Equal(t, raw, openAICPSSessionKey(c, a, headers, nil))
}

func TestOpenAICPSActualColdDialCannotBypassOpenBreakerWithBusyConnection(t *testing.T) {
	s := cpsWSService(newStagedPassthroughConn())
	pool := s.getOpenAIWSConnPool()
	defer pool.Close()
	d := &cpsRecoveryDialer{conn: newStagedPassthroughConn()}
	pool.setClientDialerForTest(d)
	a := cpsWSAccount()
	a.Concurrency = 4
	req := openAIWSAcquireRequest{Account: a, WSURL: "wss://chatgpt.com/backend-api/codex/responses", Headers: http.Header{}, AnchorScope: "busy_breaker"}
	lease, _, err := s.acquireOpenAICPSLease(withOpenAICPSBypass(t.Context()), pool, req, true, false)
	require.NoError(t, err)
	defer lease.Release()
	now := time.Now()
	for i := 0; i < 3; i++ {
		s.cpsRuntime().acquireColdOpening(req.WSURL, now).finish(now, false, false)
	}
	require.True(t, pool.hasOpenAICPSHotConnection(req), "the existing connection is busy")
	_, _, err = s.acquireOpenAICPSLease(withOpenAICPSBypass(t.Context()), pool, req, false, false)
	require.ErrorIs(t, err, errOpenAICPSOriginUnavailable)
	require.Equal(t, 1, d.calls, "cold dial must be blocked at the actual dial point")
	lease.Release()
	reused, _, err := s.acquireOpenAICPSLease(withOpenAICPSBypass(t.Context()), pool, req, false, false)
	require.NoError(t, err)
	reused.Release()
	require.Equal(t, 1, d.calls, "an idle compatible connection bypasses cold-opening breaker")
}

func TestOpenAICPSNativeOpeningFastMissFallsBackBeforePayload(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	d := &cpsOpeningDialer{ready: make(chan struct{}), conn: newStagedPassthroughConn()}
	s.openaiWSPassthroughDialer = d
	start := time.Now()
	frames, _, _, _, _, err := s.openOpenAICPSIngressTransport(t.Context(), c, a, "token", []byte(`{"model":"gpt-5.5","store":true}`))
	require.NoError(t, err)
	defer frames.Close()
	require.IsType(t, &openAICPSHTTPFrameConn{}, frames)
	require.Less(t, time.Since(start), 2*time.Second)
	require.Equal(t, int32(1), d.calls.Load())
	require.Empty(t, d.conn.(*stagedPassthroughConn).writes)
	url, err := s.buildOpenAIResponsesWSURL(a)
	require.NoError(t, err)
	s.cpsRuntime().mu.Lock()
	defer s.cpsRuntime().mu.Unlock()
	require.Len(t, s.cpsRuntime().breakers[url].failures, 1)
}

func TestOpenAICPSFailedTerminalCannotClearBudgetOrBindPersistedContinuation(t *testing.T) {
	require.False(t, openAICPSSuccessfulTerminal([]byte(`{"type":"response.done","response":{"status":"failed"}}`)))
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	r := &openAICPSWSTurnRuntime{service: s, ctx: t.Context(), c: c, account: a, terminalFailed: true, connectionID: "live"}
	r.request.Store(&openAICPSWSTurnRequest{body: []byte(`{"store":true}`)})
	r.bindContinuation("failed-done", "response.done")
	_, err := s.openAICPSContinuationFor(c, a, []byte(`{"previous_response_id":"failed-done"}`))
	require.ErrorContains(t, err, "not persisted")
}
