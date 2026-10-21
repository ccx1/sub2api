package service

import (
	"context"
	"io"
	"net/http"
	"sync"
	"time"

	openaiwsv2 "github.com/Wei-Shaw/sub2api/internal/service/openai_ws_v2"
	coderws "github.com/coder/websocket"
	"github.com/tidwall/gjson"
)

type openAICPSBufferedFrame struct {
	kind    coderws.MessageType
	payload []byte
	err     error
}

type openAICPSPrecommitFrameConn struct {
	mu                   sync.Mutex
	inner                openaiwsv2.FrameConn
	ctx                  context.Context
	shutdown             context.CancelFunc
	cancel               context.CancelFunc
	frames               chan openAICPSBufferedFrame
	done                 chan struct{}
	body                 []byte
	queue                []openAICPSBufferedFrame
	committed            bool
	allowAccountFailover bool
	createSeen           bool
	stateful             bool
	grace                time.Duration
	retry                int
	closeOnce            sync.Once
	closeErr             error
	restart              func(context.Context, []byte, *openAICPSReplayProof) (openaiwsv2.FrameConn, error)
}

func newOpenAICPSPrecommitFrames(ctx context.Context, inner openaiwsv2.FrameConn, restart func(context.Context, []byte, *openAICPSReplayProof) (openaiwsv2.FrameConn, error)) *openAICPSPrecommitFrameConn {
	ctx, shutdown := context.WithCancel(ctx)
	f := &openAICPSPrecommitFrameConn{ctx: ctx, shutdown: shutdown, inner: inner, restart: restart, committed: true, grace: openAICPSPrecommitGrace}
	f.startPump()
	return f
}

func (f *openAICPSPrecommitFrameConn) startPump() {
	ctx, cancel := context.WithCancel(f.ctx)
	f.cancel = cancel
	f.frames = make(chan openAICPSBufferedFrame, 1)
	f.done = make(chan struct{})
	inner, frames, done := f.inner, f.frames, f.done
	go func() {
		defer close(done)
		for {
			kind, payload, err := inner.ReadFrame(ctx)
			if ctx.Err() != nil {
				return
			}
			select {
			case frames <- openAICPSBufferedFrame{kind, payload, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
}

func (f *openAICPSPrecommitFrameConn) WriteFrame(ctx context.Context, kind coderws.MessageType, payload []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.ctx.Err(); err != nil {
		return err
	}
	if gjson.GetBytes(payload, "type").String() == "response.create" {
		f.body = append([]byte(nil), payload...)
		// 后续 turn 和此前会话写入依赖旧 socket，不能换 socket 或返回裸换号错误。
		f.committed = f.createSeen || f.stateful || openAICPSCreateDependsOnServerState(payload)
		f.createSeen = true
		f.retry = 0
	} else {
		f.stateful = true
		f.committed = true
	}
	return f.inner.WriteFrame(ctx, kind, payload)
}

func openAICPSCreateDependsOnServerState(payload []byte) bool {
	for _, field := range []string{"previous_response_id", "conversation", "conversation_id", "response_id", "last_response_id"} {
		value := gjson.GetBytes(payload, field)
		if value.Exists() && value.Type != gjson.Null && openAICPSNonemptySemantic(value) {
			return true
		}
	}
	return false
}

func (f *openAICPSPrecommitFrameConn) ReadFrame(ctx context.Context) (coderws.MessageType, []byte, error) {
	var bytes int
	var grace *time.Timer
	var graceC <-chan time.Time
	var graceDeadline time.Time
	defer func() {
		if grace != nil {
			grace.Stop()
		}
	}()
	for {
		f.mu.Lock()
		if len(f.queue) > 0 && f.committed {
			frame := f.queue[0]
			f.queue = f.queue[1:]
			f.mu.Unlock()
			return frame.kind, frame.payload, frame.err
		}
		f.mu.Unlock()
		select {
		case frame := <-f.frames:
			f.mu.Lock()
			if !graceDeadline.IsZero() && !time.Now().Before(graceDeadline) {
				f.committed = true
			}
			if f.committed {
				if len(f.queue) > 0 {
					f.queue = append(f.queue, frame)
					frame = f.queue[0]
					f.queue = f.queue[1:]
				}
				f.mu.Unlock()
				return frame.kind, frame.payload, frame.err
			}
			f.queue = append(f.queue, frame)
			bytes += len(frame.payload)
			if grace == nil {
				grace = time.NewTimer(f.grace)
				graceC = grace.C
				graceDeadline = time.Now().Add(f.grace)
			}
			event := gjson.GetBytes(frame.payload, "type").String()
			semantic := openAICPSSemanticOutput(frame.payload, event)
			proof := openAICPSFailureProof(frame.payload)
			canRetry := frame.err == nil && (event == "error" || event == "response.failed") && proof != nil && !semantic && bytes <= openAICPSPrecommitMaxBytes && f.restart != nil && gjson.GetBytes(f.body, "previous_response_id").String() == "" && !(gjson.GetBytes(f.body, "generate").Raw == "false" && !gjson.GetBytes(f.body, "store").Bool())
			limit := 3
			if proof != nil && proof.Kind == "connection" {
				limit = 1
			}
			canRetry = canRetry && f.retry < limit && time.Now().Before(graceDeadline)
			if proof != nil && proof.Kind == "account" && !f.allowAccountFailover {
				canRetry = false
			}
			if canRetry {
				proof.Headers = f.responseHeadersLocked()
				body := append([]byte(nil), f.body...)
				f.retry++
				f.cancel()
				f.inner.Close()
				<-f.done
				// 拨号期间服从本次读取消；成功交接后只由长期会话管理新 transport。
				restartCtx, cancelRestart := context.WithCancel(f.ctx)
				stopReadCancel := context.AfterFunc(ctx, cancelRestart)
				inner, err := f.restart(restartCtx, body, proof)
				handedOff := stopReadCancel()
				if !handedOff || f.ctx.Err() != nil || restartCtx.Err() != nil {
					if inner != nil {
						inner.Close()
					}
					err = ctx.Err()
					if err == nil {
						err = restartCtx.Err()
						if err == nil {
							err = f.ctx.Err()
						}
						if err == nil {
							err = context.Canceled
						}
					}
				}
				if err != nil {
					cancelRestart()
					f.mu.Unlock()
					return 0, nil, err
				}
				f.inner = &openAICPSReleasedFrameConn{FrameConn: inner, release: cancelRestart}
				f.queue = nil
				f.startPump()
				bytes = 0
				f.mu.Unlock()
				continue
			}
			if frame.err != nil || semantic || bytes > openAICPSPrecommitMaxBytes || openAIWSPassthroughIsTerminalOutput(frame.payload) || event == "error" {
				f.committed = true
			}
			f.mu.Unlock()
		case <-graceC:
			f.mu.Lock()
			f.committed = true
			f.mu.Unlock()
		case <-ctx.Done():
			return 0, nil, ctx.Err()
		case <-f.ctx.Done():
			return 0, nil, f.ctx.Err()
		}
	}
}

func (f *openAICPSPrecommitFrameConn) responseHeadersLocked() http.Header {
	if source, ok := f.inner.(openAICPSResponseHeaderSource); ok {
		return source.OpenAICPSResponseHeaders()
	}
	return nil
}
func (f *openAICPSPrecommitFrameConn) OpenAICPSResponseHeaders() http.Header {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.responseHeadersLocked()
}
func (f *openAICPSPrecommitFrameConn) Close() error {
	f.closeOnce.Do(func() {
		// 先取消长期会话，使持锁中的恢复拨号能退出，然后 join 最后一条读泵。
		f.shutdown()
		f.mu.Lock()
		cancel, inner, done := f.cancel, f.inner, f.done
		f.mu.Unlock()
		cancel()
		f.closeErr = inner.Close()
		<-done
		if f.closeErr == io.EOF {
			f.closeErr = nil
		}
	})
	return f.closeErr
}
