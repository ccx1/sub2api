package service

import (
	"context"
	"testing"
	"time"

	openaiwsv2 "github.com/Wei-Shaw/sub2api/internal/service/openai_ws_v2"
	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
)

func TestOpenAICPSNativePrecommitSuppressesRejectedProgressAndRetries(t *testing.T) {
	first := newStagedPassthroughConn()
	second := newStagedPassthroughConn()
	calls := 0
	f := newOpenAICPSPrecommitFrames(t.Context(), first, func(ctx context.Context, body []byte, proof *openAICPSReplayProof) (openaiwsv2.FrameConn, error) {
		calls++
		require.Equal(t, "capacity", proof.Kind)
		require.Contains(t, string(body), "model")
		require.NoError(t, second.WriteFrame(ctx, coderws.MessageText, body))
		second.Send(`{"type":"response.completed","response":{"id":"success","output":[]}}`)
		return second, nil
	})
	defer f.Close()
	require.NoError(t, f.WriteFrame(t.Context(), coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-5.5"}`)))
	first.Send(`{"type":"response.created","response":{"id":"discard"}}`)
	first.Send(`{"type":"error","error":{"code":"server_is_overloaded"}}`)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, payload, err := f.ReadFrame(ctx)
	require.NoError(t, err)
	require.Contains(t, string(payload), "success")
	require.NotContains(t, string(payload), "discard")
	require.Equal(t, 1, calls)
}

func TestOpenAICPSNativePrecommitNeverRetriesDeliveredToolsOrUncertainEOF(t *testing.T) {
	upstream := newStagedPassthroughConn()
	calls := 0
	f := newOpenAICPSPrecommitFrames(t.Context(), upstream, func(context.Context, []byte, *openAICPSReplayProof) (openaiwsv2.FrameConn, error) {
		calls++
		return nil, nil
	})
	defer f.Close()
	require.NoError(t, f.WriteFrame(t.Context(), coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-5.5"}`)))
	tool := `{"type":"response.output_item.added","item":{"type":"function_call","name":"exec"}}`
	upstream.Send(tool)
	upstream.Send(`{"type":"error","error":{"code":"server_is_overloaded"}}`)
	_, payload, err := f.ReadFrame(t.Context())
	require.NoError(t, err)
	require.Equal(t, tool, string(payload))
	_, _, err = f.ReadFrame(t.Context())
	require.NoError(t, err)
	require.Zero(t, calls)
}
