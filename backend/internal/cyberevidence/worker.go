package cyberevidence

import (
	"context"
	"errors"
	"sync"
	"time"
)

func (s *Service) setStatus(id int64, status string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if s.store.Status(ctx, id, status) != nil {
		s.statusFailed.Add(1)
	}
}

// Enqueue receives only a redacted, encrypted payload; raw request bodies never
// enter the queue. The parent moderation row already exposes pending status.
func (s *Service) Enqueue(id int64, p Prepared) {
	defer p.Release()
	if id <= 0 {
		return
	}
	if p.Status != "pending" {
		return
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		s.dropped.Add(1)
		s.setStatus(id, "interrupted")
		return
	}
	select {
	case s.queue <- job{id, p}:
		s.queued.Add(1)
	default:
		s.dropped.Add(1)
		s.setStatus(id, "queue_full")
	}
}
func (s *Service) write(j job) {
	for attempt := 0; attempt < 3; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err := s.store.Save(ctx, j.id, j.p, s.Config().RetentionDays)
		cancel()
		if err == nil {
			s.saved.Add(1)
			return
		}
		if errors.Is(err, ErrNotFound) {
			s.failed.Add(1)
			return
		}
		if attempt < 2 {
			timer := time.NewTimer(time.Duration(attempt+1) * 100 * time.Millisecond)
			select {
			case <-timer.C:
			case <-s.stop:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				s.failed.Add(1)
				s.setStatus(j.id, "interrupted")
				return
			}
		}
	}
	s.failed.Add(1)
	s.setStatus(j.id, "storage_failed")
}

// markInterrupted records that a queued payload was not persisted. All status
// writes during one shutdown share a deadline so an unavailable database cannot
// stall process exit for the size of the queue.
func (s *Service) markInterrupted(id int64, deadline time.Time) {
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	if s.store.Status(ctx, id, "interrupted") != nil {
		s.statusFailed.Add(1)
	}
}
func (s *Service) run() {
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var interruptDeadline time.Time
			for j := range s.queue {
				select {
				case <-s.stop:
					if interruptDeadline.IsZero() {
						interruptDeadline = time.Now().Add(time.Second)
					}
					s.dropped.Add(1)
					s.markInterrupted(j.id, interruptDeadline)
					continue
				default:
				}
				s.write(j)
			}
		}()
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	defer close(s.done)
	for {
		select {
		case <-s.stop:
			wg.Wait()
			return
		case <-ticker.C:
			if !s.refresh() {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_, err := s.store.Cleanup(ctx, s.Config().RetentionDays)
			cancel()
			if err != nil {
				s.cleanupFailed.Add(1)
			}
		}
	}
}
func (s *Service) Close() {
	s.once.Do(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.closed = true
		close(s.queue)
		close(s.stop)
	})
	<-s.done
}
func (s *Service) Stats() Stats {
	return Stats{
		Queued: s.queued.Load(), Saved: s.saved.Load(), Failed: s.failed.Load(),
		Dropped: s.dropped.Load(), StatusWriteFailed: s.statusFailed.Load(),
		CleanupFailed: s.cleanupFailed.Load(), ConfigLoadFailed: s.configFailed.Load(),
		EncryptionReady: s.ready, QueueDepth: len(s.queue), QueueCapacity: cap(s.queue),
	}
}
