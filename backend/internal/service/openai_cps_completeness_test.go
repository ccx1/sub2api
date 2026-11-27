package service

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOpenAICPSNativeUnstoredNewChainRequiresWSDespiteOpenOrigin(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	u := newStagedPassthroughConn()
	s.openaiWSPassthroughDialer = &cpsStagedPassthroughDialer{stagedPassthroughDialer: stagedPassthroughDialer{conn: u}}
	url, err := s.buildOpenAIResponsesWSURL(a)
	require.NoError(t, err)
	for i := 0; i < 3; i++ {
		s.cpsRuntime().acquireColdOpening(url, time.Now()).finish(time.Now(), false, false)
	}
	frames, _, _, _, _, err := s.openOpenAICPSIngressTransport(t.Context(), c, a, "token", []byte(`{"model":"gpt-5.5","store":false}`))
	require.NoError(t, err)
	defer frames.Close()
	_, httpFallback := frames.(*openAICPSHTTPFrameConn)
	require.False(t, httpFallback, "ordinary IDE non-persisted new chain must retain the websocket")
}

func TestOpenAICPSHTTPAdapterKeepsEventTypeAndResponseHeaders(t *testing.T) {
	body := []byte(`{"type":"response.create","model":"gpt-5.5","store":true}`)
	s, u, a, c, _ := cpsHTTPFixture(t, body, "event: error\ndata: {\"error\":{\"code\":\"rate_limit_exceeded\"}}\n\n")
	u.resp.Header.Set("x-codex-primary-used-percent", "100")
	f := newOpenAICPSHTTPFrameConn(t.Context(), s, c, a, "token")
	defer f.Close()
	require.NoError(t, f.WriteFrame(t.Context(), 1, body))
	_, payload, err := f.ReadFrame(t.Context())
	require.NoError(t, err)
	require.Contains(t, string(payload), `"type":"error"`)
	require.Equal(t, "100", f.OpenAICPSResponseHeaders().Get("x-codex-primary-used-percent"))
}

func TestOpenAICPSOpeningGlobalLimitAndForcedWSWaitCancellation(t *testing.T) {
	r := (&OpenAIGatewayService{}).cpsRuntime()
	var releases []func()
	for i := 0; i < 16; i++ {
		release, err := r.acquireOpeningSlot(t.Context(), false)
		require.NoError(t, err)
		releases = append(releases, release)
	}
	_, err := r.acquireOpeningSlot(t.Context(), false)
	require.ErrorIs(t, err, errOpenAICPSOpeningCapacity)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = r.acquireOpeningSlot(ctx, true)
	require.ErrorIs(t, err, context.Canceled)
	for _, release := range releases {
		release()
		release()
	}
	require.Empty(t, r.openingSlots)
}

type cpsInternalReaderConn struct{ *stagedPassthroughConn }

func (*cpsInternalReaderConn) RequiresReaderLoop() bool { return true }

type cpsStaticResponseHeaders struct{ headers http.Header }

func (s *cpsStaticResponseHeaders) OpenAICPSResponseHeaders() http.Header { return s.headers.Clone() }

func TestOpenAICPSMetadataIsNotRevertedByStaticTransportHeaders(t *testing.T) {
	u := newStagedPassthroughConn()
	h := make(http.Header)
	h.Set("x-codex-turn-state", "old")
	h.Set("x-codex-primary-used-percent", "10")
	f := &openAICPSObservedFrameConn{FrameConn: u, state: newOpenAICPSResponseState(h, nil), headerSource: &cpsStaticResponseHeaders{h}}
	defer f.Close()
	u.Send(`{"type":"response.metadata","headers":{"x-codex-turn-state":"current","x-codex-primary-used-percent":"80"}}`)
	u.Send(`{"type":"response.created","response":{"id":"one"}}`)
	u.Send(`{"type":"response.output_text.delta","delta":"visible"}`)
	for i := 0; i < 2; i++ {
		_, _, err := f.ReadFrame(t.Context())
		require.NoError(t, err)
		require.Equal(t, "current", f.OpenAICPSResponseHeaders().Get("x-codex-turn-state"))
		require.Equal(t, "80", f.OpenAICPSResponseHeaders().Get("x-codex-primary-used-percent"))
	}
	// 下个 HTTP turn 即使返回同值头，也必须成为该 turn 的初始事实。
	require.NoError(t, f.WriteFrame(t.Context(), 1, []byte(`{"type":"response.create"}`)))
	u.Send(`{"type":"response.created","response":{"id":"two"}}`)
	_, _, err := f.ReadFrame(t.Context())
	require.NoError(t, err)
	require.Equal(t, "old", f.OpenAICPSResponseHeaders().Get("x-codex-turn-state"))
}

func TestOpenAICPSMetadataAcceptsNestedAndMultivalueHeaders(t *testing.T) {
	state := newOpenAICPSResponseState(nil, nil)
	require.True(t, state.Observe([]byte(`{"type":"response.metadata","headers":{"openai-model":"outer"},"response":{"headers":{"OpenAI-Model":["nested","ignored"],"x-codex-turn-state":["next"],"authorization":["private"],"x-request-id":"bad\r\nheader"}}}`)))
	h := state.Headers()
	require.Equal(t, "nested", h.Get("openai-model"))
	require.Equal(t, "next", h.Get("x-codex-turn-state"))
	require.Empty(t, h.Get("authorization"))
	require.Empty(t, h.Get("x-request-id"))
}

func TestOpenAICPSHTTPMetadataWithoutTypeUpdatesForwardedHeaders(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":true}`)
	metadata := "event: response.metadata\ndata: {\"response\":{\"headers\":{\"x-codex-turn-state\":[\"current\"],\"openai-model\":\"gpt-5.5\"}}}\n\n"
	s, _, a, c, w := cpsHTTPFixture(t, body, metadata+cpsHTTPStream)
	result, err := s.Forward(t.Context(), c, a, body)
	require.NoError(t, err)
	require.Equal(t, "current", result.UpstreamHeaders.Get("x-codex-turn-state"))
	require.Equal(t, "current", w.Header().Get("x-codex-turn-state"))
	require.Contains(t, w.Body.String(), metadata)
}

func TestOpenAICPSIdleInternalFramesUpdateStateWithoutDiscardingContinuation(t *testing.T) {
	u := &cpsInternalReaderConn{newStagedPassthroughConn()}
	var quotas atomic.Int32
	state := newOpenAICPSResponseState(nil, func(h http.Header) { require.Equal(t, "80", h.Get("x-codex-primary-used-percent")); quotas.Add(1) })
	conn := newOpenAIWSConn("cps_idle", 7, u, nil, state)
	defer conn.close()
	u.Send(`{"type":"codex.rate_limits","rate_limits":{"primary":{"used_percent":80,"window_minutes":300,"reset_after_seconds":50}}}`)
	u.Send(`{"type":"response.metadata","headers":{"x-codex-turn-state":"current","authorization":"never"}}`)
	require.Eventually(t, func() bool { return state.Headers().Get("x-codex-turn-state") == "current" }, time.Second, time.Millisecond)
	require.Equal(t, int32(1), quotas.Load())
	require.Empty(t, state.Headers().Get("authorization"))
	require.False(t, conn.readerLoopPending())
	require.True(t, conn.tryAcquire())
	conn.release()
}

func TestOpenAICPSBodyOnlyChildThreadsUseSeparatePoolsAndFailureBudgets(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	_ = s
	h := http.Header{"Session-Id": {"root"}}
	one := []byte(`{"model":"gpt-5.5","client_metadata":{"session_id":"root","thread_id":"child-one"}}`)
	two := []byte(`{"model":"gpt-5.5","client_metadata":{"session_id":"root","thread_id":"child-two"}}`)
	require.NotEmpty(t, openAICPSSessionKey(c, a, h, one))
	require.NotEqual(t, openAICPSSessionKey(c, a, h, one), openAICPSSessionKey(c, a, h, two))
	require.NotEqual(t, openAICPSPoolScope(c, a, h, one), openAICPSPoolScope(c, a, h, two))
}
