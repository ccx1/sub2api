package service

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type cpsControlTestConn struct {
	frames chan openAIWSClientRead
	writes chan []byte
	closed chan struct{}
	once   sync.Once
}

func newCPSControlTestConn() *cpsControlTestConn {
	return &cpsControlTestConn{frames: make(chan openAIWSClientRead, 40), writes: make(chan []byte, 8), closed: make(chan struct{})}
}

func (c *cpsControlTestConn) ReadFrame(ctx context.Context) (coderws.MessageType, []byte, error) {
	select {
	case frame, ok := <-c.frames:
		if !ok {
			return 0, nil, io.EOF
		}
		return frame.messageType, frame.payload, nil
	case <-c.closed:
		return 0, nil, io.EOF
	case <-ctx.Done():
		return 0, nil, ctx.Err()
	}
}

func (c *cpsControlTestConn) WriteFrame(ctx context.Context, _ coderws.MessageType, payload []byte) error {
	select {
	case c.writes <- append([]byte(nil), payload...):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *cpsControlTestConn) Close() error { c.once.Do(func() { close(c.closed) }); return nil }
func (c *cpsControlTestConn) send(payload string) {
	c.frames <- openAIWSClientRead{coderws.MessageText, []byte(payload)}
}

func cpsControlRead(t *testing.T, c *openAICPSWSControlFrameConn) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	kind, payload, err := c.ReadFrame(ctx)
	require.NoError(t, err)
	require.Equal(t, coderws.MessageText, kind)
	return payload
}

func TestOpenAICPSWSControlsQueueKeepsInterruptImmediateAndRaw(t *testing.T) {
	inner := newCPSControlTestConn()
	c := newOpenAICPSWSControlFrameConn(context.Background(), inner)
	defer c.Stop()
	require.True(t, c.StartTurn())
	c.ObserveResponse([]byte(`{"type":"response.created","response":{"id":"resp_1"}}`))
	next := "{ \"type\":\"response.create\", \"model\":\"gpt-5.5\", \"input\":[] }"
	interrupt := "{ \"type\":\"response.interrupt\", \"mode\":\"discard_partial_items\", \"response_id\":\"resp_1\" }"
	inner.send(next)
	inner.send(interrupt)
	require.Equal(t, interrupt, string(cpsControlRead(t, c)))
	inner.send(interrupt)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, _, err := c.ReadFrame(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	c.FinishTurn()
	require.Equal(t, next, string(cpsControlRead(t, c)))
	require.False(t, c.StartTurn(), "delivered create reserves the next active turn")
	c.ObserveResponse([]byte(`{"type":"response.created","response":{"id":"resp_2"}}`))
	inner.send(`{"type":"response.interrupt","mode":"discard_partial_items","response_id":"resp_2"}`)
	require.Equal(t, "resp_2", gjson.GetBytes(cpsControlRead(t, c), "response_id").String())
}

func TestOpenAICPSWSControlsRejectInvalidTargetWithoutClosingTurn(t *testing.T) {
	inner := newCPSControlTestConn()
	c := newOpenAICPSWSControlFrameConn(context.Background(), inner)
	defer c.Stop()
	require.True(t, c.StartTurn())
	c.ObserveResponse([]byte(`{"type":"response.created","response":{"id":"resp_active"}}`))
	for _, frame := range []string{
		`{"type":"response.interrupt","mode":"wrong","response_id":"resp_active"}`,
		`{"type":"response.interrupt","mode":"discard_partial_items","response_id":"resp_other"}`,
		`{"type":"response.interrupt","mode":"discard_partial_items","response_id":1}`,
	} {
		inner.send(frame)
	}
	inner.send(`{"type":"response.interrupt","mode":"discard_partial_items","response_id":"resp_active"}`)
	require.Equal(t, "resp_active", gjson.GetBytes(cpsControlRead(t, c), "response_id").String())
	for _, field := range []string{"mode", "response_id", "response_id"} {
		select {
		case payload := <-inner.writes:
			require.Equal(t, "error", gjson.GetBytes(payload, "type").String())
			require.Equal(t, field, gjson.GetBytes(payload, "error.param").String())
		case <-time.After(time.Second):
			t.Fatal("missing protocol error")
		}
	}
	c.FinishTurn()
	inner.send(`{"type":"response.interrupt","mode":"discard_partial_items","response_id":"resp_active"}`)
	require.Eventually(t, func() bool { return len(inner.writes) == 1 }, time.Second, time.Millisecond)
}

func TestOpenAICPSWSControlsBoundedQueueAndDisconnect(t *testing.T) {
	for _, scenario := range []string{"overflow", "disconnect", "cancellation"} {
		t.Run(scenario, func(t *testing.T) {
			inner := newCPSControlTestConn()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c := newOpenAICPSWSControlFrameConn(ctx, inner)
			defer c.Stop()
			require.True(t, c.StartTurn())
			var want error
			switch scenario {
			case "overflow":
				for i := 0; i <= openAICPSWSPendingFrameLimit; i++ {
					inner.send(`{"type":"response.create","input":[]}`)
				}
				want = errOpenAICPSWSQueueOverflow
			case "disconnect":
				inner.send(`{"type":"response.create","input":[]}`)
				close(inner.frames)
				want = io.EOF
			case "cancellation":
				cancel()
				want = context.Canceled
			}
			readCtx, stop := context.WithTimeout(context.Background(), time.Second)
			defer stop()
			_, _, err := c.ReadFrame(readCtx)
			require.True(t, errors.Is(err, want), "got %v, want %v", err, want)
			c.Stop()
			select {
			case <-c.done:
			default:
				t.Fatal("consumer not joined")
			}
		})
	}
}

func TestOpenAICPSWSControlsStopBeforeReadAndClose(t *testing.T) {
	inner := newCPSControlTestConn()
	c := newOpenAICPSWSControlFrameConn(context.Background(), inner)
	c.Stop()
	require.NoError(t, c.Close())
	_, _, err := c.ReadFrame(context.Background())
	require.ErrorIs(t, err, context.Canceled)
}
