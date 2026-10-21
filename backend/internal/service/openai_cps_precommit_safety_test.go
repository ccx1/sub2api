package service

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/requestcapture"
	openaiwsv2 "github.com/Wei-Shaw/sub2api/internal/service/openai_ws_v2"
	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
)

const cpsPrecommitRejected = `{"type":"error","error":{"code":"server_is_overloaded"}}`
const cpsPrecommitCreate = `{"type":"response.create","model":"gpt-5.5","store":true}`

func TestOpenAICPSNativePrecommitOnlyFreshFirstCreateCanRecover(t *testing.T) {
	for _, prior := range []string{"completed turn", "session.update", "conversation.item.create", "response.interrupt"} {
		t.Run(prior, func(t *testing.T) {
			upstream := newStagedPassthroughConn()
			calls := 0
			f := newOpenAICPSPrecommitFrames(t.Context(), upstream, func(context.Context, []byte, *openAICPSReplayProof) (openaiwsv2.FrameConn, error) {
				calls++
				return nil, nil
			})
			defer f.Close()
			if prior == "completed turn" {
				require.NoError(t, f.WriteFrame(t.Context(), coderws.MessageText, []byte(cpsPrecommitCreate)))
				upstream.Send(`{"type":"response.completed","response":{"output":[]}}`)
				_, _, err := f.ReadFrame(t.Context())
				require.NoError(t, err)
			} else {
				require.NoError(t, f.WriteFrame(t.Context(), coderws.MessageText, []byte(`{"type":"`+prior+`"}`)))
			}
			require.NoError(t, f.WriteFrame(t.Context(), coderws.MessageText, []byte(cpsPrecommitCreate)))
			upstream.Send(cpsPrecommitRejected)
			_, payload, err := f.ReadFrame(t.Context())
			require.NoError(t, err)
			require.Equal(t, cpsPrecommitRejected, string(payload))
			require.Zero(t, calls)
		})
	}
}

func TestOpenAICPSNativePrecommitNeverRecoversConversationBoundCreate(t *testing.T) {
	for _, field := range []string{"previous_response_id", "conversation", "conversation_id", "response_id", "last_response_id"} {
		t.Run(field, func(t *testing.T) {
			upstream := newStagedPassthroughConn()
			calls := 0
			f := newOpenAICPSPrecommitFrames(t.Context(), upstream, func(context.Context, []byte, *openAICPSReplayProof) (openaiwsv2.FrameConn, error) {
				calls++
				return nil, nil
			})
			defer f.Close()
			require.NoError(t, f.WriteFrame(t.Context(), coderws.MessageText, []byte(`{"type":"response.create","`+field+`":"old-state"}`)))
			upstream.Send(cpsPrecommitRejected)
			_, payload, err := f.ReadFrame(t.Context())
			require.NoError(t, err)
			require.Equal(t, cpsPrecommitRejected, string(payload))
			require.Zero(t, calls)
		})
	}
}

func TestOpenAICPSNativePrecommitGraceStartsAtFirstCachedFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first, second := newStagedPassthroughConn(), newStagedPassthroughConn()
		calls := 0
		f := newOpenAICPSPrecommitFrames(t.Context(), first, func(context.Context, []byte, *openAICPSReplayProof) (openaiwsv2.FrameConn, error) {
			calls++
			second.Send(`{"type":"response.completed","response":{"id":"recovered","output":[]}}`)
			return second, nil
		})
		defer f.Close()
		require.NoError(t, f.WriteFrame(t.Context(), coderws.MessageText, []byte(cpsPrecommitCreate)))
		go func() {
			time.Sleep(3 * time.Second)
			first.Send(`{"type":"response.created","response":{"output":[]}}`)
			time.Sleep(time.Second)
			first.Send(cpsPrecommitRejected)
		}()
		_, payload, err := f.ReadFrame(t.Context())
		require.NoError(t, err)
		require.Contains(t, string(payload), "recovered")
		require.Equal(t, 1, calls)
	})
}

func TestOpenAICPSNativePrecommitGraceExpiryNeverRecovers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		upstream := newStagedPassthroughConn()
		calls := 0
		f := newOpenAICPSPrecommitFrames(t.Context(), upstream, func(context.Context, []byte, *openAICPSReplayProof) (openaiwsv2.FrameConn, error) {
			calls++
			return nil, nil
		})
		defer f.Close()
		f.grace = 100 * time.Millisecond
		require.NoError(t, f.WriteFrame(t.Context(), coderws.MessageText, []byte(cpsPrecommitCreate)))
		progress := `{"type":"response.created","response":{"output":[]}}`
		upstream.Send(progress)
		_, payload, err := f.ReadFrame(t.Context())
		require.NoError(t, err)
		require.Equal(t, progress, string(payload))
		upstream.Send(cpsPrecommitRejected)
		_, payload, err = f.ReadFrame(t.Context())
		require.NoError(t, err)
		require.Equal(t, cpsPrecommitRejected, string(payload))
		require.Zero(t, calls)
	})
}

func TestOpenAICPSNativePrecommitRecoveryOutlivesOneReadContext(t *testing.T) {
	first, second := newStagedPassthroughConn(), newStagedPassthroughConn()
	var recoveryCtx context.Context
	f := newOpenAICPSPrecommitFrames(t.Context(), first, func(ctx context.Context, _ []byte, _ *openAICPSReplayProof) (openaiwsv2.FrameConn, error) {
		recoveryCtx = ctx
		second.Send(`{"type":"response.output_text.delta","delta":"first"}`)
		return second, nil
	})
	defer f.Close()
	require.NoError(t, f.WriteFrame(t.Context(), coderws.MessageText, []byte(cpsPrecommitCreate)))
	first.Send(cpsPrecommitRejected)
	readCtx, cancelRead := context.WithCancel(t.Context())
	_, _, err := f.ReadFrame(readCtx)
	require.NoError(t, err)
	cancelRead()
	require.NoError(t, recoveryCtx.Err(), "单次读完成不能取消恢复出的长期 HTTP transport")
	second.Send(`{"type":"response.completed","response":{"id":"done","output":[]}}`)
	_, payload, err := f.ReadFrame(t.Context())
	require.NoError(t, err)
	require.Contains(t, string(payload), "done")
	require.NoError(t, f.Close())
	require.ErrorIs(t, recoveryCtx.Err(), context.Canceled)
}

func TestOpenAICPSNativePrecommitCloseCancelsAndJoinsRecovery(t *testing.T) {
	upstream := newStagedPassthroughConn()
	started := make(chan struct{})
	f := newOpenAICPSPrecommitFrames(t.Context(), upstream, func(ctx context.Context, _ []byte, _ *openAICPSReplayProof) (openaiwsv2.FrameConn, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	require.NoError(t, f.WriteFrame(t.Context(), coderws.MessageText, []byte(cpsPrecommitCreate)))
	upstream.Send(cpsPrecommitRejected)
	done := make(chan error, 1)
	go func() { _, _, err := f.ReadFrame(t.Context()); done <- err }()
	<-started
	require.NoError(t, f.Close())
	require.ErrorIs(t, <-done, context.Canceled)
	require.NoError(t, f.Close())
}

func TestOpenAICPSNativePrecommitReadCancelStopsRecoveryDial(t *testing.T) {
	upstream := newStagedPassthroughConn()
	started := make(chan struct{})
	f := newOpenAICPSPrecommitFrames(t.Context(), upstream, func(ctx context.Context, _ []byte, _ *openAICPSReplayProof) (openaiwsv2.FrameConn, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	defer f.Close()
	require.NoError(t, f.WriteFrame(t.Context(), coderws.MessageText, []byte(cpsPrecommitCreate)))
	upstream.Send(cpsPrecommitRejected)
	readCtx, cancelRead := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { _, _, err := f.ReadFrame(readCtx); done <- err }()
	<-started
	cancelRead()
	require.ErrorIs(t, <-done, context.Canceled)
}

func TestOpenAICPSNativeRestartRejectsLaterTurnsWithoutAccountFailover(t *testing.T) {
	r := &openAICPSWSTurnRuntime{}
	r.completed.Store(1)
	_, err := r.restartBeforeCommit(t.Context(), []byte(cpsPrecommitCreate), &openAICPSReplayProof{Kind: "account"})
	var failover *UpstreamFailoverError
	require.Error(t, err)
	require.NotErrorAs(t, err, &failover)
}

func TestOpenAICPSNativeFirstTurnAccountProofReachesHandlerWithoutClientOutput(t *testing.T) {
	body := []byte(cpsPrecommitCreate)
	s, _, a, c, _ := cpsHTTPFixture(t, body, "")
	c.Set("api_key", &APIKey{ID: 91})
	r := &openAICPSWSTurnRuntime{service: s, ctx: t.Context(), c: c, account: a}
	r.active.Store(1)
	upstream := newStagedPassthroughConn()
	f := newOpenAICPSPrecommitFrames(t.Context(), upstream, r.restartBeforeCommit)
	f.allowAccountFailover = true
	defer f.Close()
	require.NoError(t, f.WriteFrame(t.Context(), coderws.MessageText, body))
	upstream.Send(`{"type":"response.created","response":{"id":"discard"}}`)
	upstream.Send(`{"type":"error","error":{"code":"token_revoked"}}`)
	_, payload, err := f.ReadFrame(t.Context())
	var failover *UpstreamFailoverError
	require.ErrorAs(t, err, &failover)
	require.Empty(t, payload)
	require.Equal(t, http.StatusUnauthorized, failover.StatusCode)
}

func TestOpenAICPSNativeFailedRestartExpiresOldContinuation(t *testing.T) {
	body := []byte(cpsPrecommitCreate)
	s, _, a, c, _ := cpsHTTPFixture(t, body, "")
	r := &openAICPSWSTurnRuntime{service: s, ctx: t.Context(), c: c, account: a, connectionID: "old-socket", nativeWS: true}
	r.active.Store(1)
	s.bindOpenAICPSContinuation(t.Context(), c, a, []byte(`{"store":false}`), "old-response", r.connectionID)
	_, err := r.restartBeforeCommit(t.Context(), body, &openAICPSReplayProof{Kind: "account"})
	require.Error(t, err)
	_, err = s.openAICPSContinuationFor(c, a, []byte(`{"previous_response_id":"old-response"}`))
	require.ErrorContains(t, err, "not persisted")
	require.Empty(t, r.connectionID)
	require.False(t, r.nativeWS)
}

func TestOpenAICPSNativeRestartInvalidatesOldConnectionAndKeepsWrappers(t *testing.T) {
	for _, httpFallback := range []bool{false, true} {
		t.Run(map[bool]string{false: "websocket", true: "http"}[httpFallback], func(t *testing.T) {
			body := []byte(cpsPrecommitCreate)
			s, _, a, c, _ := cpsHTTPFixture(t, body, "")
			dialer := &cpsRecoveryDialer{conn: newStagedPassthroughConn()}
			if httpFallback {
				dialer.status, dialer.failures = http.StatusUpgradeRequired, 1
			}
			s.openaiWSPassthroughDialer = dialer
			ctx := withOpenAICPSBypass(t.Context())
			r := &openAICPSWSTurnRuntime{service: s, ctx: ctx, c: c, account: a, token: "token", connectionID: "old-socket", nativeWS: true}
			r.active.Store(1)
			s.bindOpenAICPSContinuation(ctx, c, a, []byte(`{"store":false}`), "old-response", r.connectionID)
			frames, err := r.restartBeforeCommit(ctx, body, &openAICPSReplayProof{Kind: "capacity"})
			require.NoError(t, err)
			defer frames.Close()
			require.NotEqual(t, "old-socket", r.connectionID)
			require.Equal(t, !httpFallback, r.nativeWS)
			_, err = s.openAICPSContinuationFor(c, a, []byte(`{"previous_response_id":"old-response"}`))
			require.ErrorContains(t, err, "not persisted")
			released := frames.(*openAICPSReleasedFrameConn)
			observed := released.FrameConn.(*openAICPSObservedFrameConn)
			_, ok := observed.FrameConn.(*randomProxyObservedWSFrameConn)
			require.True(t, ok)
			s.bindOpenAICPSContinuation(ctx, c, a, []byte(`{"store":false}`), "new-response", r.connectionID)
			require.NoError(t, frames.Close())
			_, err = s.openAICPSContinuationFor(c, a, []byte(`{"previous_response_id":"new-response"}`))
			require.ErrorContains(t, err, "not persisted")
		})
	}
}

func TestOpenAICPSNativeRestartCaptureKeepsProxyAndHeaderObservers(t *testing.T) {
	ctx := requestcapture.WithSession(t.Context(), &requestcapture.Session{})
	r := &openAICPSWSTurnRuntime{service: &OpenAIGatewayService{}, account: cpsWSAccount()}
	observed := r.observeRestartedFrames(ctx, newStagedPassthroughConn(), nil, "gpt-5.5")
	defer observed.Close()
	captured, ok := observed.FrameConn.(*captureUpstreamFrameConn)
	require.True(t, ok)
	_, ok = captured.FrameConn.(*randomProxyObservedWSFrameConn)
	require.True(t, ok)
}

func TestOpenAICPSReleasedFrameCloseReleasesOnlyOnce(t *testing.T) {
	var calls atomic.Int32
	f := &openAICPSReleasedFrameConn{FrameConn: newStagedPassthroughConn(), release: func() { calls.Add(1) }}
	var joined sync.WaitGroup
	for range 4 {
		joined.Go(func() { require.NoError(t, f.Close()) })
	}
	joined.Wait()
	require.Equal(t, int32(1), calls.Load())
}
