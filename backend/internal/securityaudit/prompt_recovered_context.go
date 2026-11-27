package securityaudit

import (
	"context"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"time"
)

func (s *PromptService) enqueueRecovered(req Request) error {
	// Eight in-flight jobs, <=128KiB each, no waiting queue, <=30s lifetime.
	// Acquire before cloning so an overload never retains unbounded plaintext.
	if len(req.Body) > 128*1024 {
		return errors.New("recovered audit payload too large")
	}
	select {
	case s.recoveredSlots <- struct{}{}:
	default:
		if s.metrics != nil {
			s.metrics.IncDropped()
		}
		LogWarn(EventEnqueueDropped, map[string]any{"request_id": req.RequestID, "status": "dropped", "error_code": "recovered_enqueue_busy"})
		return ErrQueueFull
	}
	s.lifecycleMu.Lock()
	background := s.background
	if background == nil || s.stopping {
		s.lifecycleMu.Unlock()
		<-s.recoveredSlots
		return errors.New("prompt audit service not started")
	}
	s.enqueueWG.Add(1)
	s.lifecycleMu.Unlock()
	copy := req.Clone()
	go func() {
		defer s.enqueueWG.Done()
		defer func() { <-s.recoveredSlots }()
		defer func() {
			if recover() != nil {
				LogError(EventProcessFailed, map[string]any{"request_id": copy.RequestID, "status": "failed", "error_code": "recovered_worker_panic"})
			}
		}()
		ctx, cancel := context.WithTimeout(background, 30*time.Second)
		defer cancel()
		if err := s.processRecovered(ctx, copy); err != nil {
			if s.metrics != nil {
				s.metrics.IncRecordFailed()
			}
			LogWarn(EventProcessFailed, map[string]any{"request_id": copy.RequestID, "status": "failed", "error_code": "recovered_audit_failed"})
		}
	}()
	return nil
}

func (s *PromptService) processRecovered(ctx context.Context, req Request) error {
	ctx = service.WithRecoveredContextPrivacy(ctx)
	cfg, ok := s.config.Active()
	if !ok || cfg.EffectiveMode() != ModeAsync || !cfg.IncludesGroup(req.GroupID) {
		return nil
	}
	snapshot, err := ExtractPromptSnapshot(req)
	if errors.Is(err, ErrNoPromptText) {
		return nil
	}
	if err != nil {
		return err
	}
	decision, err := s.evaluator.evaluate(ctx, cfg, snapshot, false)
	if err != nil {
		return err
	}
	if decision == nil || decision.Result == nil {
		return errors.New("recovered audit result unavailable")
	}
	_, err = s.repo.RecordRecoveredAsync(ctx, snapshot, cfg.ConfigVersion, decision.Result, cfg.StorePassEvents)
	return err
}
