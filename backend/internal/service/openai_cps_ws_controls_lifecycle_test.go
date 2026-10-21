package service

import (
	"context"
	"testing"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAICPSWSQueuedCreateDoesNotBlockInterruptAndSameConnectionContinuation(t *testing.T) {
	upstream := newStagedPassthroughConn()
	svc := cpsWSService(upstream)
	account := cpsWSAccount()
	server, done := startPassthroughLifecycleServer(t, t.Context(), svc, account)
	defer server.Close()
	client := dialCPSLifecycleClient(t, server)
	defer client.CloseNow()
	first := requirePassthroughUpstreamWrite(t, upstream, 2*time.Second)
	require.False(t, gjson.GetBytes(first, "store").Bool())
	upstream.Send(`{"type":"response.created","response":{"id":"resp_interrupt"}}`)
	_, err := readPassthroughLifecycleFrame(t, client, 2*time.Second)
	require.NoError(t, err)
	next := `{"type":"response.create","model":"gpt-5.1","previous_response_id":"resp_interrupt","input":"continue"}`
	require.NoError(t, client.Write(t.Context(), coderws.MessageText, []byte(next)))
	interrupt := ` {"type":"response.interrupt","mode":"discard_partial_items","response_id":"resp_interrupt"} `
	require.NoError(t, client.Write(t.Context(), coderws.MessageText, []byte(interrupt)))
	require.NoError(t, client.Write(t.Context(), coderws.MessageText, []byte(interrupt)))
	require.Equal(t, interrupt, string(requirePassthroughUpstreamWrite(t, upstream, 2*time.Second)))
	select {
	case extra := <-upstream.writes:
		t.Fatalf("active response received a duplicate interrupt or queued create: %s", extra)
	case <-time.After(30 * time.Millisecond):
	}
	terminal := `{"type":"response.incomplete","response":{"id":"resp_interrupt","incomplete_details":{"reason":"interrupted"},"usage":{"input_tokens":1,"output_tokens":1}}}`
	upstream.Send(terminal)
	frame, err := readPassthroughLifecycleFrame(t, client, 2*time.Second)
	require.NoError(t, err)
	require.Equal(t, terminal, string(frame))
	queued := requirePassthroughUpstreamWrite(t, upstream, 2*time.Second)
	require.Equal(t, "resp_interrupt", gjson.GetBytes(queued, "previous_response_id").String())
	require.Equal(t, "continue", gjson.GetBytes(queued, "input.0.content.0.text").String())
	upstream.Send(`{"type":"response.completed","response":{"id":"resp_next","usage":{"input_tokens":1,"output_tokens":1}}}`)
	_, err = readPassthroughLifecycleFrame(t, client, 2*time.Second)
	require.NoError(t, err)
	require.NoError(t, client.Close(coderws.StatusNormalClosure, "done"))
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("CPS relay did not join after client close")
	}
	_, err = svc.openAICPSContinuationFor(nil, account, []byte(`{"previous_response_id":"resp_interrupt"}`))
	require.ErrorContains(t, err, "not persisted")
}

func TestOpenAICPSWSInvalidInterruptStaysLocalAndDoesNotEndTurn(t *testing.T) {
	upstream := newStagedPassthroughConn()
	server, done := startPassthroughLifecycleServer(t, t.Context(), cpsWSService(upstream), cpsWSAccount())
	defer server.Close()
	client := dialCPSLifecycleClient(t, server)
	defer client.CloseNow()
	requirePassthroughUpstreamWrite(t, upstream, 2*time.Second)
	upstream.Send(`{"type":"response.created","response":{"id":"resp_active"}}`)
	_, err := readPassthroughLifecycleFrame(t, client, 2*time.Second)
	require.NoError(t, err)
	require.NoError(t, client.Write(t.Context(), coderws.MessageText,
		[]byte(`{"type":"response.interrupt","mode":"discard_partial_items","response_id":"resp_other"}`)))
	frame, err := readPassthroughLifecycleFrame(t, client, 2*time.Second)
	require.NoError(t, err)
	require.Equal(t, "response_id", gjson.GetBytes(frame, "error.param").String())
	require.Empty(t, upstream.writes)
	upstream.Send(`{"type":"response.completed","response":{"id":"resp_active","usage":{"input_tokens":1,"output_tokens":1}}}`)
	_, err = readPassthroughLifecycleFrame(t, client, 2*time.Second)
	require.NoError(t, err)
	require.NoError(t, client.Close(coderws.StatusNormalClosure, "done"))
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("CPS relay did not stop")
	}
}

func TestOpenAICPSWSBareUpstreamErrorReleasesTurnAndDoesNotHangQueue(t *testing.T) {
	upstream := newStagedPassthroughConn()
	server, done := startPassthroughLifecycleServer(t, t.Context(), cpsWSService(upstream), cpsWSAccount())
	defer server.Close()
	client := dialCPSLifecycleClient(t, server)
	defer client.CloseNow()
	requirePassthroughUpstreamWrite(t, upstream, 2*time.Second)
	upstream.Send(`{"type":"error","error":{"type":"server_error","message":"failed"}}`)
	frame, err := readPassthroughLifecycleFrame(t, client, 2*time.Second)
	require.NoError(t, err)
	require.Contains(t, string(frame), `"type":"error"`)
	select {
	case err := <-done:
		require.ErrorContains(t, err, "CPS upstream returned an error")
	case <-time.After(3 * time.Second):
		t.Fatal("bare upstream error left CPS turn or queue active")
	}
	require.Empty(t, upstream.writes)
}

func TestOpenAICPSWSContinuationRequiresConfirmedInterrupt(t *testing.T) {
	for _, reason := range []string{"interrupted", "max_output_tokens"} {
		t.Run(reason, func(t *testing.T) {
			r := newCPSWSAccountingRuntime()
			r.connectionID = "one-connection"
			r.controls = newOpenAICPSWSControlFrameConn(t.Context(), newCPSControlTestConn())
			defer r.controls.Stop()
			require.True(t, r.controls.StartTurn())
			r.controls.ObserveResponse([]byte(`{"type":"response.created","response":{"id":"resp_bound"}}`))
			require.NoError(t, r.controls.acceptInterrupt(openAIWSClientRead{messageType: coderws.MessageText,
				payload: []byte(`{"type":"response.interrupt","mode":"discard_partial_items","response_id":"resp_bound"}`)}))
			r.request.Store(&openAICPSWSTurnRequest{body: []byte(`{"model":"gpt-5.1","store":false}`)})
			r.confirmedInterrupt = reason == "interrupted"
			r.bindContinuation("resp_bound", "response.incomplete")
			binding, err := r.service.openAICPSContinuationFor(nil, r.account, []byte(`{"previous_response_id":"resp_bound"}`))
			if reason == "interrupted" {
				require.NoError(t, err)
				require.Equal(t, "connection_local", binding.scope)
				require.Equal(t, "one-connection", binding.connection)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestOpenAICPSWSStoreFalseExpiresAndStoreTrueSurvivesConnectionClose(t *testing.T) {
	r := newCPSWSAccountingRuntime()
	r.connectionID = "same-connection"
	for _, stored := range []struct{ value, id string }{{"false", "resp_local"}, {"true", "resp_stored"}} {
		r.request.Store(&openAICPSWSTurnRequest{body: []byte(`{"model":"gpt-5.1","store":` + stored.value + `}`)})
		r.bindContinuation(stored.id, "response.completed")
	}
	r.service.expireOpenAICPSConnection(r.connectionID)
	_, err := r.service.openAICPSContinuationFor(nil, r.account, []byte(`{"previous_response_id":"resp_local"}`))
	require.Error(t, err)
	binding, err := r.service.openAICPSContinuationFor(nil, r.account, []byte(`{"previous_response_id":"resp_stored"}`))
	require.NoError(t, err)
	require.Equal(t, "persisted", binding.scope)
	require.Empty(t, binding.connection)
	r.ctx = context.Background()
}
