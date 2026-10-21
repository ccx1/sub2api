package service

import (
	"context"
	"net/http"
	"sync"
)

type openAICPSCookieWrite struct {
	ctx   context.Context
	lease *OpenAICPSCookieLease
}

var openAICPSCookieWrites = struct {
	once  sync.Once
	queue chan openAICPSCookieWrite
}{queue: make(chan openAICPSCookieWrite, 128)}

// CompleteOpenAICPSCookie captures headers and releases the final-egress lease.
// Persistence is bounded and asynchronous so it does not delay the first byte.
func CompleteOpenAICPSCookie(ctx context.Context, lease *OpenAICPSCookieLease, headers http.Header) {
	if lease == nil {
		return
	}
	lease.complete.Do(func() {
		lease.ObserveOpenAICPSCookieHeaders(headers)
		lease.finishCookieResponse(ctx)
	})
}

func (lease *openAICPSCookieLease) finishCookieResponse(ctx context.Context) {
	defer lease.ReleaseOpenAICPSCookie()
	if lease.repo == nil {
		return
	}
	lease.account.mu.Lock()
	if !lease.account.dirty || lease.account.writeQueued {
		lease.account.mu.Unlock()
		return
	}
	lease.account.writeQueued = true
	lease.account.mu.Unlock()
	openAICPSCookieWrites.once.Do(func() {
		for range 4 {
			go func() {
				for item := range openAICPSCookieWrites.queue {
					_ = item.lease.PersistOpenAICPSCookies(item.ctx, nil)
				}
			}()
		}
	})
	select {
	case openAICPSCookieWrites.queue <- openAICPSCookieWrite{ctx: context.WithoutCancel(ctx), lease: lease}:
	default:
		// 队列满时保留 dirty，下一次同账号响应会再尝试写入。
		lease.account.mu.Lock()
		lease.account.writeQueued = false
		lease.account.mu.Unlock()
	}
}
