package service

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	openaiwsv2 "github.com/Wei-Shaw/sub2api/internal/service/openai_ws_v2"
	coderws "github.com/coder/websocket"
	"github.com/tidwall/gjson"
)

const openAICPSWSPendingFrameLimit = 32

var errOpenAICPSWSQueueOverflow = errors.New("too many pending CPS websocket requests")

// 单独消费现有连接读者，防止排队的 create 挡住活动响应的 interrupt。
// 不持有账号/dialer，不迁移连接，也不重放已发出的请求。
type openAICPSWSControlFrameConn struct {
	inner           openaiwsv2.FrameConn
	ctx             context.Context
	cancel          context.CancelFunc
	start           sync.Once
	done            chan struct{}
	wake            chan struct{}
	mu              sync.Mutex
	queue           []openAIWSClientRead
	control         *openAIWSClientRead
	active          bool
	responseID      string
	interrupted     bool
	lastInterrupted bool
	err             error
}

func newOpenAICPSWSControlFrameConn(ctx context.Context, inner openaiwsv2.FrameConn) *openAICPSWSControlFrameConn {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithCancel(ctx)
	return &openAICPSWSControlFrameConn{inner: inner, ctx: ctx, cancel: cancel,
		done: make(chan struct{}), wake: make(chan struct{}, 1)}
}

// 第一轮在写上游前调用；之后 ReadFrame 在交付 create 时自动预留活动轮。
func (c *openAICPSWSControlFrameConn) StartTurn() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active || c.err != nil {
		return false
	}
	c.active, c.responseID, c.interrupted = true, "", false
	return true
}

// 在活动上游 response.created 到达时调用，先于下行写出。
func (c *openAICPSWSControlFrameConn) ObserveResponse(payload []byte) {
	if gjson.GetBytes(payload, "type").String() != "response.created" {
		return
	}
	id := gjson.GetBytes(payload, "response.id")
	if id.Type != gjson.String || id.String() == "" {
		return
	}
	c.mu.Lock()
	if c.active && c.responseID == "" {
		c.responseID = id.String()
	}
	c.mu.Unlock()
}

// 必须在终态计费/下行处理完成后调用，避免下一轮覆盖上一轮的结算状态。
func (c *openAICPSWSControlFrameConn) FinishTurn() {
	c.mu.Lock()
	c.lastInterrupted = c.interrupted
	c.active, c.responseID, c.interrupted, c.control = false, "", false, nil
	c.mu.Unlock()
	c.notify()
}

// Interrupted reports whether the current turn received one validated control
// frame. The value is read before FinishTurn when deciding continuation scope.
func (c *openAICPSWSControlFrameConn) Interrupted() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.interrupted
}

func (c *openAICPSWSControlFrameConn) LastTurnInterrupted() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastInterrupted
}

func (c *openAICPSWSControlFrameConn) ReadFrame(ctx context.Context) (coderws.MessageType, []byte, error) {
	c.start.Do(func() { go c.readLoop() })
	for {
		if err := ctx.Err(); err != nil {
			return 0, nil, err
		}
		if err := c.ctx.Err(); err != nil {
			return 0, nil, err
		}
		c.mu.Lock()
		frame, ready := c.nextFrame()
		err := c.err
		c.mu.Unlock()
		if err != nil {
			return 0, nil, err
		}
		if ready {
			return frame.messageType, frame.payload, nil
		}
		select {
		case <-ctx.Done():
			return 0, nil, ctx.Err()
		case <-c.ctx.Done():
			return 0, nil, c.ctx.Err()
		case <-c.wake:
		}
	}
}

func (c *openAICPSWSControlFrameConn) nextFrame() (openAIWSClientRead, bool) {
	if c.control != nil {
		frame := *c.control
		c.control = nil
		return frame, true
	}
	if c.active || len(c.queue) == 0 {
		return openAIWSClientRead{}, false
	}
	frame := c.queue[0]
	c.queue[0] = openAIWSClientRead{}
	c.queue = c.queue[1:]
	if gjson.GetBytes(frame.payload, "type").String() == "response.create" {
		c.active, c.responseID, c.interrupted = true, "", false
	}
	return frame, true
}

func (c *openAICPSWSControlFrameConn) readLoop() {
	defer close(c.done)
	if c.inner == nil {
		c.setError(errOpenAIWSConnClosed)
		return
	}
	for {
		kind, payload, err := c.inner.ReadFrame(c.ctx)
		if err != nil {
			c.setError(err)
			return
		}
		frame := openAIWSClientRead{kind, payload}
		if err = c.queueFrame(frame); err != nil {
			c.setError(err)
			return
		}
	}
}

func (c *openAICPSWSControlFrameConn) queueFrame(frame openAIWSClientRead) error {
	if frame.messageType == coderws.MessageText && gjson.GetBytes(frame.payload, "type").String() == "response.interrupt" {
		return c.acceptInterrupt(frame)
	}
	c.mu.Lock()
	if len(c.queue) >= openAICPSWSPendingFrameLimit {
		c.mu.Unlock()
		return NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, errOpenAICPSWSQueueOverflow.Error(), errOpenAICPSWSQueueOverflow)
	}
	c.queue = append(c.queue, frame)
	c.mu.Unlock()
	c.notify()
	return nil
}

func (c *openAICPSWSControlFrameConn) acceptInterrupt(frame openAIWSClientRead) error {
	field := "mode"
	mode, id := gjson.GetBytes(frame.payload, "mode"), gjson.GetBytes(frame.payload, "response_id")
	c.mu.Lock()
	valid := gjson.ValidBytes(frame.payload) && gjson.ParseBytes(frame.payload).IsObject() && mode.Type == gjson.String && mode.String() == "discard_partial_items"
	if valid {
		field = "response_id"
		valid = id.Type == gjson.String && id.String() != "" && c.active && id.String() == c.responseID
	}
	if valid && !c.interrupted {
		c.interrupted = true
		c.control = &frame
	}
	c.mu.Unlock()
	if !valid {
		return c.writeProtocolError(field)
	}
	c.notify()
	return nil
}

func (c *openAICPSWSControlFrameConn) writeProtocolError(field string) error {
	payload, _ := json.Marshal(map[string]any{"type": "error", "error": map[string]string{
		"type": "invalid_request_error", "code": "invalid_value", "param": field,
		"message": "invalid CPS response.interrupt " + field,
	}})
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	return c.inner.WriteFrame(ctx, coderws.MessageText, payload)
}

func (c *openAICPSWSControlFrameConn) setError(err error) {
	c.mu.Lock()
	c.err, c.queue, c.control = err, nil, nil
	c.mu.Unlock()
	c.notify()
}

func (c *openAICPSWSControlFrameConn) notify() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *openAICPSWSControlFrameConn) WriteFrame(ctx context.Context, kind coderws.MessageType, payload []byte) error {
	return c.inner.WriteFrame(ctx, kind, payload)
}

// Stop 只取消并加入本模块消费者，连接和共享 socket reader 仍由原 handler 回收。
func (c *openAICPSWSControlFrameConn) Stop() {
	c.cancel()
	c.start.Do(func() { close(c.done) })
	<-c.done
}

func (c *openAICPSWSControlFrameConn) Close() error {
	c.cancel()
	var err error
	if c.inner != nil {
		err = c.inner.Close()
	}
	c.Stop()
	return err
}

var _ openaiwsv2.FrameConn = (*openAICPSWSControlFrameConn)(nil)
