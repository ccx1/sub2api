package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"sync"
	"time"
)

const openAICPSPrecommitMaxBytes = 128 * 1024
const openAICPSPrecommitGrace = 2500 * time.Millisecond

type openAICPSPrefetchedBody struct {
	prefix   *bytes.Reader
	inner    io.ReadCloser
	events   <-chan openAICPSRead
	stop     func()
	once     sync.Once
	current  []byte
	readErr  error
	finished bool
	closed   chan struct{}
}

func (b *openAICPSPrefetchedBody) Read(p []byte) (int, error) {
	if b.prefix.Len() > 0 {
		return b.prefix.Read(p)
	}
	for len(b.current) == 0 && !b.finished {
		select {
		case event := <-b.events:
			b.current, b.readErr = event.data, event.err
		case <-b.closed:
			return 0, io.ErrClosedPipe
		}
		if b.readErr != nil {
			b.finished = true
		}
	}
	if len(b.current) > 0 {
		n := copy(p, b.current)
		b.current = b.current[n:]
		return n, nil
	}
	if b.readErr != nil {
		return 0, b.readErr
	}
	return 0, io.EOF
}

func (b *openAICPSPrefetchedBody) Close() error {
	b.once.Do(func() { close(b.closed); b.stop() })
	return nil
}
func (b *openAICPSPrefetchedBody) OpenAICPSResponseHeaders() http.Header {
	if source, ok := b.inner.(openAICPSResponseHeaderSource); ok {
		return source.OpenAICPSResponseHeaders()
	}
	return nil
}

// 只缓存提交前的有界原始字节；没有上游明确拒绝证据时，断流不能推断为未执行。
func (s *OpenAIGatewayService) prefetchOpenAICPS(ctx context.Context, resp *http.Response, body []byte, start time.Time) (*openAICPSReplayProof, error) {
	if !isEventStreamResponse(resp.Header) {
		return nil, nil
	}
	inner := resp.Body
	events, stop := newOpenAICPSReadPump(inner)
	b := &openAICPSPrefetchedBody{prefix: bytes.NewReader(nil), inner: inner, events: events, stop: stop, closed: make(chan struct{})}
	resp.Body = b
	var cached []byte
	defer func() { b.prefix = bytes.NewReader(cached) }()
	scan := &openAICPSPrecommitScan{}
	var grace *time.Timer
	var graceC <-chan time.Time
	defer func() {
		if grace != nil {
			grace.Stop()
		}
	}()
	timeout := s.openAICPSFirstOutputTimeout(nil, body)
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	remaining := time.Until(start.Add(timeout))
	if remaining <= 0 {
		return nil, errOpenAISSEFirstOutput
	}
	first := time.NewTimer(remaining)
	defer first.Stop()
	graceBudget := openAICPSPrecommitGrace
	if remaining < 2*graceBudget {
		graceBudget = remaining / 2
	}
	for {
		select {
		case event := <-events:
			cached = append(cached, event.data...)
			// HTTP/1.1 分块传输（CPS 兼容 TLS 默认走 HTTP/1.1）和 gzip 解压常把末事件与
			// EOF/读错误放在同一次 Read 里返回，而读泵发出该事件后就已退出。下面任何
			// 提前返回都必须先记下结束状态，否则回放完前缀后读取会永久阻塞，请求要挂到
			// 流空闲超时才结算用量、释放账号并发。
			if event.err != nil {
				b.readErr, b.finished = event.err, true
			}
			if len(event.data) > 0 && grace == nil {
				grace = time.NewTimer(graceBudget)
				graceC = grace.C
			}
			scan.push(event.data)
			if scan.semantic || len(cached) > openAICPSPrecommitMaxBytes {
				return nil, nil
			}
			if scan.proof != nil {
				if source, ok := inner.(openAICPSResponseHeaderSource); ok {
					if h := source.OpenAICPSResponseHeaders(); h != nil {
						resp.Header = h
					}
				}
				scan.proof.Headers = resp.Header.Clone()
				return scan.proof, nil
			}
			if scan.terminal || event.err != nil {
				return nil, nil
			}
		case <-graceC:
			return nil, nil
		case <-first.C:
			return nil, errOpenAISSEFirstOutput
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
