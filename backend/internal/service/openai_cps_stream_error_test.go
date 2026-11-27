//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
)

const cpsSparkModel = "gpt-5.3-codex-spark"

func TestOpenAICPSHTTPBareErrorWithOpenStreamFinishesWithinFailureDrainBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		body := []byte(`{"model":"gpt-5.5","stream":true}`)
		s, u, a, c, w := cpsHTTPFixture(t, body, "")
		reader, writer := io.Pipe()
		u.resp.Body = reader
		stop := make(chan struct{})
		defer close(stop)
		frame := "data: {\"type\":\"error\",\"error\":{\"message\":\"terminal rejection\"}}\n\n"
		go func() { defer writer.Close(); _, _ = io.WriteString(writer, frame); <-stop }()
		start := time.Now()
		_, err := s.Forward(t.Context(), c, a, body)
		require.ErrorContains(t, err, "terminal rejection")
		require.LessOrEqual(t, time.Since(start), openAICPSFailureDrainTimeout+time.Millisecond)
		require.Equal(t, frame, w.Body.String())
		require.Len(t, u.requests, 1)
	})
}

func cpsStreamErrorProtection(t *testing.T, s *OpenAIGatewayService) *oauth429RateLimitRepo {
	t.Helper()
	repo := &oauth429RateLimitRepo{}
	s.rateLimitService = NewRateLimitService(repo, nil, s.cfg, nil, nil)
	s.rateLimitService.SetAccountRuntimeBlocker(s)
	return repo
}

func cpsSparkQuotaHeaders() http.Header {
	h := make(http.Header)
	h.Set("x-request-id", "cps-error-request")
	h.Set("x-codex-primary-used-percent", "100")
	h.Set("x-codex-primary-reset-after-seconds", "604800")
	h.Set("x-codex-primary-window-minutes", "10080")
	h.Set("x-codex-secondary-used-percent", "20")
	h.Set("x-codex-secondary-reset-after-seconds", "3600")
	h.Set("x-codex-secondary-window-minutes", "300")
	return h
}

func assertCPSSparkOnlyBlocked(t *testing.T, s *OpenAIGatewayService, a *Account, repo *oauth429RateLimitRepo) {
	t.Helper()
	require.Equal(t, 1, repo.setModelRateLimitCalls, "one terminal must produce one protection mutation")
	require.Equal(t, cpsSparkModel, repo.lastModelRateLimitKey)
	require.Greater(t, time.Until(repo.lastModelRateLimitedUntil), 6*24*time.Hour, "retain exhausted window reset headers")
	require.Zero(t, repo.setRateLimitedCalls)
	require.False(t, s.isOpenAIAccountRuntimeBlocked(a), "other models on the account must stay schedulable")
}

func TestOpenAICPSHTTPBareErrorPreservesBytesAndSparkProtection(t *testing.T) {
	body := []byte(`{"model":"gpt-5.3-codex-spark","stream":true}`)
	payload := `{"error":{"type":"rate_limit_error","code":"rate_limit_exceeded","message":"Spark quota reached"}}`
	stream := "event: error\r\ndata: " + payload + "\r\n\r\ndata: [DONE]\r\n\r\n"
	s, u, a, c, w := cpsHTTPFixture(t, body, stream)
	repo := cpsStreamErrorProtection(t, s)
	u.resp.Header = cpsSparkQuotaHeaders()
	u.resp.Header.Set("Content-Type", "text/event-stream")
	result, err := s.Forward(t.Context(), c, a, body)
	var failure *openAICPSStreamError
	require.ErrorAs(t, err, &failure)
	require.Equal(t, http.StatusTooManyRequests, failure.StatusCode)
	require.Equal(t, "error", failure.EventType)
	require.Equal(t, cpsSparkModel, failure.Model)
	require.Equal(t, payload, string(failure.Payload))
	require.Equal(t, "cps-error-request", failure.Headers.Get("x-request-id"))
	require.Equal(t, stream, w.Body.String())
	require.Equal(t, "error", result.UpstreamTerminalEvent)
	require.Len(t, u.requests, 1, "a semantic error must not replay the submitted POST")
	var failover *UpstreamFailoverError
	require.NotErrorAs(t, err, &failover)
	assertCPSSparkOnlyBlocked(t, s, a, repo)
}

func TestOpenAICPSHTTPUnaryFailedPreservesErrorAndAppliesProtectionOnce(t *testing.T) {
	body := []byte(`{"model":"gpt-5.3-codex-spark","stream":false}`)
	final := `{"id":"resp_failed","status":"failed","error":{"code":"rate_limit_exceeded","message":"final Spark failure"},"usage":{"input_tokens":9,"output_tokens":2}}`
	bare := `{"type":"error","error":{"code":"rate_limit_exceeded","message":"pending failure"}}`
	failed := `{"type":"response.failed","response":` + final + `}`
	stream := "data: " + bare + "\n\ndata: " + failed + "\n\ndata: " + failed + "\n\n"
	s, u, a, c, w := cpsHTTPFixture(t, body, stream)
	repo := cpsStreamErrorProtection(t, s)
	u.resp.Header = cpsSparkQuotaHeaders()
	u.resp.Header.Set("Content-Type", "text/event-stream")
	result, err := s.Forward(t.Context(), c, a, body)
	var failure *openAICPSStreamError
	require.ErrorAs(t, err, &failure)
	require.Equal(t, "final Spark failure", err.Error())
	require.Equal(t, failed, string(failure.Payload))
	require.Equal(t, "response.failed", result.UpstreamTerminalEvent)
	require.Equal(t, final, w.Body.String())
	require.Equal(t, 9, result.Usage.InputTokens)
	require.False(t, result.UsageUnavailable)
	require.Len(t, u.requests, 1)
	assertCPSSparkOnlyBlocked(t, s, a, repo)
}

func TestOpenAICPSHTTPUnaryBareErrorDoesNotBecomeMissingTerminal(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":false}`)
	payload := `{"type":"error","error":{"code":"invalid_request_error","message":"Unsupported field custom_flag"}}`
	s, u, a, c, w := cpsHTTPFixture(t, body, "data: "+payload+"\n\n")
	result, err := s.Forward(t.Context(), c, a, body)
	require.ErrorContains(t, err, "Unsupported field custom_flag")
	require.Equal(t, payload, w.Body.String())
	require.Equal(t, "error", result.UpstreamTerminalEvent)
	require.Len(t, u.requests, 1)
}

func TestOpenAICPSObserverFragmentedFailureKeepsRequestModelAndFrozenHeaders(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	repo := cpsStreamErrorProtection(t, s)
	headers := cpsSparkQuotaHeaders()
	result := &OpenAIForwardResult{UpstreamModel: cpsSparkModel, UpstreamHeaders: headers}
	o := newOpenAICPSResponseObserver(s, c, a, result, time.Now(), 1<<20)
	headers.Del("x-codex-primary-used-percent")
	payload := "event: response.failed\r\ndata: {\"type\":\"response.failed\",\r\ndata: \"response\":{\"model\":\"response-display-alias\",\"error\":{\"code\":\"rate_limit_exceeded\",\"message\":\"Spark quota reached\"}}}\r\n\r\n"
	for _, b := range []byte(payload) {
		require.NoError(t, o.push([]byte{b}))
	}
	o.finish()
	o.finish()
	o.applyFailureSideEffects()
	require.Equal(t, cpsSparkModel, o.failure.Model, "protection uses the actual submitted model, not a response alias")
	require.Equal(t, "100", o.failure.Headers.Get("x-codex-primary-used-percent"))
	assertCPSSparkOnlyBlocked(t, s, a, repo)
}

func TestOpenAICPSObserverBareErrorCannotBeClearedBySuccessfulTerminal(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	repo := cpsStreamErrorProtection(t, s)
	o := newOpenAICPSResponseObserver(s, c, a, &OpenAIForwardResult{UpstreamModel: cpsSparkModel, UpstreamHeaders: cpsSparkQuotaHeaders()}, time.Now(), 1<<20)
	require.NoError(t, o.push([]byte("data: {\"type\":\"error\",\"error\":{\"code\":\"rate_limit_exceeded\"}}\n\n")))
	require.Zero(t, repo.setModelRateLimitCalls, "wait for the authoritative response terminal")
	require.NoError(t, o.push([]byte("data: {\"type\":\"response.completed\",\"response\":"+cpsHTTPFinal+"}\n\n")))
	o.finish()
	o.applyFailureSideEffects()
	require.NotNil(t, o.failure)
	require.Equal(t, "error", o.failure.EventType)
	require.Equal(t, "error", o.result.UpstreamTerminalEvent)
	assertCPSSparkOnlyBlocked(t, s, a, repo)
}

func TestOpenAICPSObserverFailedWithoutDetailsRetainsBareFailure(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	repo := cpsStreamErrorProtection(t, s)
	o := newOpenAICPSResponseObserver(s, c, a, &OpenAIForwardResult{UpstreamModel: cpsSparkModel, UpstreamHeaders: cpsSparkQuotaHeaders()}, time.Now(), 1<<20)
	require.NoError(t, o.push([]byte("data: {\"type\":\"error\",\"error\":{\"code\":\"rate_limit_exceeded\",\"message\":\"original quota error\"}}\n\n")))
	require.NoError(t, o.push([]byte("data: {\"type\":\"response.failed\",\"response\":{\"id\":\"resp_failed\",\"status\":\"failed\"}}\n\n")))
	o.finish()
	o.applyFailureSideEffects()
	require.Equal(t, "original quota error", o.failure.Error())
	require.Equal(t, "response.failed", o.result.UpstreamTerminalEvent)
	assertCPSSparkOnlyBlocked(t, s, a, repo)
}

type cpsFailureReadCloser struct {
	data []byte
}

func (b *cpsFailureReadCloser) Read(p []byte) (int, error) {
	if len(b.data) == 0 {
		return 0, io.ErrUnexpectedEOF
	}
	n := copy(p, b.data)
	b.data = b.data[n:]
	return n, io.ErrUnexpectedEOF
}
func (*cpsFailureReadCloser) Close() error { return nil }

func TestOpenAICPSHTTPErrorThenReadFailureRetainsSpecificFailure(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":false}`)
	payload := `{"type":"error","error":{"message":"specific upstream failure"}}`
	s, u, a, c, w := cpsHTTPFixture(t, body, "")
	u.resp.Body = &cpsFailureReadCloser{data: []byte("data: " + payload)}
	_, err := s.Forward(t.Context(), c, a, body)
	var failure *openAICPSStreamError
	require.ErrorAs(t, err, &failure)
	require.Equal(t, "specific upstream failure", err.Error())
	require.False(t, errors.Is(err, io.ErrUnexpectedEOF))
	require.Equal(t, payload, w.Body.String())
}

type cpsStreamErrorDialer struct {
	*openAIWSSingleConnDialer
	headers http.Header
}

func (d *cpsStreamErrorDialer) DialWithTLS(ctx context.Context, endpoint string, headers http.Header, proxy string, _ *tlsfingerprint.Profile) (openAIWSClientConn, int, http.Header, error) {
	return d.Dial(ctx, endpoint, headers, proxy)
}

func (d *cpsStreamErrorDialer) Dial(context.Context, string, http.Header, string) (openAIWSClientConn, int, http.Header, error) {
	return d.conn, http.StatusSwitchingProtocols, d.headers.Clone(), nil
}

func TestOpenAICPSHTTPPooledWSBareErrorKeepsQuotaAndNeverFallsBack(t *testing.T) {
	body := []byte(`{"model":"gpt-5.3-codex-spark","stream":true}`)
	s, u, a, c, w := cpsHTTPFixture(t, body, "")
	s.cfg = cpsWSService(newStagedPassthroughConn()).cfg
	a.Concurrency = 2
	a.Extra["openai_oauth_responses_websockets_v2_mode"] = OpenAIWSIngressModeCtxPool
	repo := cpsStreamErrorProtection(t, s)
	conn := &cpsHTTPWSStagedConn{newStagedPassthroughConn(), make(chan []byte, 1)}
	pool := s.getOpenAIWSConnPool()
	defer pool.Close()
	pool.setClientDialerForTest(&cpsStreamErrorDialer{&openAIWSSingleConnDialer{conn: conn}, cpsSparkQuotaHeaders()})
	payload := `{"type":"error","error":{"type":"rate_limit_error","code":"rate_limit_exceeded","message":"pooled Spark quota reached"}}`
	go func() {
		select {
		case <-conn.sent:
			conn.Send(payload)
		case <-t.Context().Done():
		}
	}()
	result, err := s.Forward(t.Context(), c, a, body)
	var failure *openAICPSStreamError
	require.ErrorAs(t, err, &failure)
	require.Equal(t, payload, string(failure.Payload))
	require.Equal(t, "data: "+payload+"\n\n", w.Body.String())
	require.Equal(t, "error", result.UpstreamTerminalEvent)
	require.Empty(t, u.requests, "a sent websocket failure must never fall back to HTTP")
	assertCPSSparkOnlyBlocked(t, s, a, repo)
}

func TestOpenAICPSHTTPJSONErrorPreservesPayloadAndProtection(t *testing.T) {
	body := []byte(`{"model":"gpt-5.3-codex-spark","stream":false}`)
	payload := `{"error":{"type":"rate_limit_error","code":"rate_limit_exceeded","message":"JSON Spark quota reached"}}`
	s, u, a, c, w := cpsHTTPFixture(t, body, "")
	repo := cpsStreamErrorProtection(t, s)
	u.resp.Header = cpsSparkQuotaHeaders()
	u.resp.Header.Set("Content-Type", "application/json")
	u.resp.Body = io.NopCloser(strings.NewReader(payload))
	result, err := s.Forward(t.Context(), c, a, body)
	var failure *openAICPSStreamError
	require.ErrorAs(t, err, &failure)
	require.Equal(t, payload, w.Body.String())
	require.Equal(t, "JSON Spark quota reached", err.Error())
	require.Equal(t, "error", result.UpstreamTerminalEvent)
	assertCPSSparkOnlyBlocked(t, s, a, repo)
}

func TestOpenAICPSObserverTransientFailureUsesModelScopedCooldown(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	a.Type = AccountTypeAPIKey
	cpsStreamErrorProtection(t, s)
	for range 2 {
		o := newOpenAICPSResponseObserver(s, c, a, &OpenAIForwardResult{UpstreamModel: "gpt-5.5"}, time.Now(), 1<<20)
		require.NoError(t, o.push([]byte("data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"type\":\"server_error\",\"status_code\":500,\"message\":\"temporary upstream failure\"}}}\n\n")))
		o.finish()
		o.applyFailureSideEffects()
		require.Equal(t, http.StatusInternalServerError, o.failure.StatusCode)
	}
	require.True(t, s.isOpenAIAccountModelRuntimeBlocked(a, "gpt-5.5"))
	require.False(t, s.isOpenAIAccountModelRuntimeBlocked(a, "gpt-5.6-terra"))
	require.False(t, s.isOpenAIAccountRuntimeBlocked(a))
}

type cpsStreamQualityRepo struct {
	oauth429RateLimitRepo
	failures int
}

func (r *cpsStreamQualityRepo) ApplyQuality5xx(context.Context, int64) error {
	r.failures++
	return nil
}
func (*cpsStreamQualityRepo) RecordQualityRecoverySuccess(context.Context, int64, int) error {
	return nil
}

func TestOpenAICPSObserverQualityFailureAppliedOnceAfterClientDisconnect(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	repo := &cpsStreamQualityRepo{}
	s.rateLimitService = NewRateLimitService(repo, nil, s.cfg, nil, nil)
	ctx, cancel := context.WithCancel(c.Request.Context())
	c.Request = c.Request.WithContext(ctx)
	cancel()
	o := newOpenAICPSResponseObserver(s, c, a, &OpenAIForwardResult{UpstreamModel: "gpt-5.5"}, time.Now(), 1<<20)
	frame := "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"server_is_overloaded\",\"message\":\"at capacity\"}}}\n\n"
	require.NoError(t, o.push([]byte(frame+frame)))
	o.finish()
	o.applyFailureSideEffects()
	require.Equal(t, 1, repo.failures, "client cancellation and error audit must not skip or duplicate quality protection")
}
