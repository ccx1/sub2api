package service

import (
	"context"
	"errors"
	"sync"
	"time"
)

var errOpenAICPSOriginUnavailable = errors.New("CPS websocket origin is temporarily unavailable")

func (p *openAIWSConnPool) hasOpenAICPSHotConnection(req openAIWSAcquireRequest) bool {
	ap, ok := p.getAccountPool(req.Account.ID)
	if !ok {
		return false
	}
	compat := openAIWSAcquireCompatibility(req)
	ap.mu.Lock()
	defer ap.mu.Unlock()
	for _, conn := range ap.conns {
		if conn != nil && conn.matchesHandshakeCompatibility(compat) && !conn.unusable.Load() {
			return true
		}
	}
	return false
}

type openAICPSOpeningResult struct {
	lease *openAIWSConnLease
	err   error
}

type openAICPSPoolOpening struct {
	runtime           *openAICPSRuntime
	key               string
	mu                sync.Mutex
	permit            *openAICPSOpeningPermit
	missed, cancelled bool
	required          bool
	release           func()
}

func (o *openAICPSPoolOpening) begin(ctx context.Context) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.cancelled {
		return context.Canceled
	}
	release, err := o.runtime.acquireOpeningSlot(ctx, o.required)
	if err != nil {
		return err
	}
	o.release = release
	if !o.required {
		permit := o.runtime.acquireColdOpening(o.key, time.Now())
		if permit == nil {
			release()
			o.release = nil
			return errOpenAICPSOriginUnavailable
		}
		o.permit = permit
	}
	if o.missed {
		o.permit.finish(time.Now(), false, false)
	}
	return nil
}

func (o *openAICPSPoolOpening) finish(success, missed, cancelled bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.missed, o.cancelled = o.missed || missed, o.cancelled || cancelled
	o.permit.finish(time.Now(), success && !o.missed, o.cancelled)
}

func (o *openAICPSPoolOpening) dialFinished(success, cancelled bool) {
	o.finish(success, false, cancelled)
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.release != nil {
		o.release()
		o.release = nil
	}
}

func (o *openAICPSPoolOpening) detached() *openAICPSPoolOpening {
	if o == nil {
		return nil
	}
	return &openAICPSPoolOpening{runtime: o.runtime, key: o.key, required: o.required}
}

func (s *OpenAIGatewayService) acquireOpenAICPSLease(ctx context.Context, pool *openAIWSConnPool, req openAIWSAcquireRequest, cold, fast bool) (*openAIWSConnLease, bool, error) {
	opening := &openAICPSPoolOpening{runtime: s.cpsRuntime(), key: req.WSURL, required: req.CPSWSRequired}
	req.CPSOpening = opening
	if !fast {
		openingCtx, cancel := context.WithTimeout(ctx, s.openAIWSAcquireTimeout())
		defer cancel()
		lease, err := pool.Acquire(openingCtx, req)
		opening.finish(err == nil, false, openAICPSOpeningCancelled(ctx, err))
		return lease, false, err
	}
	// 800ms 只约束业务等待，冷握手继续完成供后续请求复用，不发送业务正文。
	openingCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.openAIWSAcquireTimeout())
	completed := make(chan openAICPSOpeningResult)
	abandoned := make(chan struct{})
	go func() {
		defer cancel()
		lease, err := pool.Acquire(openingCtx, req)
		select {
		case completed <- openAICPSOpeningResult{lease, err}:
		case <-abandoned:
			opening.finish(err == nil, false, openAICPSOpeningCancelled(openingCtx, err))
			if lease != nil {
				lease.Release()
			}
		}
	}()
	defer close(abandoned)
	timer := time.NewTimer(800 * time.Millisecond)
	defer timer.Stop()
	select {
	case result := <-completed:
		opening.finish(result.err == nil, false, openAICPSOpeningCancelled(ctx, result.err))
		return result.lease, false, result.err
	case <-timer.C:
		opening.finish(false, true, false)
		return nil, true, nil
	case <-ctx.Done():
		cancel()
		opening.finish(false, false, true)
		return nil, false, ctx.Err()
	}
}

func openAICPSOpeningCancelled(ctx context.Context, err error) bool {
	if ctx.Err() != nil || IsOpenAITurnAdmissionError(err) || errors.Is(err, ErrOpenAICodexTicketUnavailable) || errors.Is(err, errOpenAIWSConnQueueFull) || errors.Is(err, errOpenAIWSPoolChanged) {
		return true
	}
	var dial *openAIWSDialError
	return errors.As(err, &dial) && dial.StatusCode >= 400 && dial.StatusCode < 500 && dial.StatusCode != 408 && dial.StatusCode != 409 && dial.StatusCode != 425 && dial.StatusCode != 426
}
