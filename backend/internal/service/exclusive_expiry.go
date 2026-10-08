package service

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

type ExclusiveExpiryWorker struct {
	service *ExclusiveHostingService
	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
}

func NewExclusiveExpiryWorker(service *ExclusiveHostingService) *ExclusiveExpiryWorker {
	return &ExclusiveExpiryWorker{service: service}
}
func (w *ExclusiveExpiryWorker) Start() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cancel != nil || w.service == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	w.done = make(chan struct{})
	go w.run(ctx, w.done)
}
func (w *ExclusiveExpiryWorker) run(ctx context.Context, done chan struct{}) {
	defer close(done)
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			check, cancel := context.WithTimeout(ctx, 30*time.Second)
			_, err := w.service.FinalizeExpired(check, 50)
			cancel()
			if err != nil {
				slog.Warn("exclusive_expiry_failed", "error", err)
			}
		}
	}
}
func (w *ExclusiveExpiryWorker) Stop() {
	w.mu.Lock()
	cancel, done := w.cancel, w.done
	w.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
	w.mu.Lock()
	if w.done == done {
		w.cancel = nil
		w.done = nil
	}
	w.mu.Unlock()
}
