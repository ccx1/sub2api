package service

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"
)

func (s *QualityAdmissionService) Start() {
	if s == nil || s.repo == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel, s.done = cancel, make(chan struct{})
	go s.loop(ctx, s.done)
}

func (s *QualityAdmissionService) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	cancel, done := s.cancel, s.done
	if cancel != nil {
		cancel()
	}
	s.mu.Unlock()
	if done != nil {
		<-done
	}
	s.mu.Lock()
	if s.done == done {
		s.cancel, s.done = nil, nil
	}
	s.mu.Unlock()
}

func (s *QualityAdmissionService) loop(ctx context.Context, done chan struct{}) {
	defer close(done)
	interval := s.tickInterval
	if interval <= 0 {
		interval = 15 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		s.runTick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *QualityAdmissionService) runTick(ctx context.Context) {
	defer func() {
		if recover() != nil {
			slog.Error("quality_admission_tick_failed")
		}
	}()
	checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	err := s.repo.Reconcile(checkCtx)
	cancel()
	if err != nil {
		slog.Warn("quality_admission_reconcile_failed", "error", err)
		return
	}
	var workers sync.WaitGroup
	for i := 0; i < 4 && ctx.Err() == nil; i++ {
		workers.Add(1)
		go func() { defer workers.Done(); s.runClaim(ctx) }()
	}
	workers.Wait()
}

func (s *QualityAdmissionService) runClaim(ctx context.Context) {
	defer func() {
		if recover() != nil {
			slog.Error("quality_admission_worker_failed")
		}
	}()
	claimCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	claim, err := s.repo.Claim(claimCtx)
	cancel()
	if err != nil {
		slog.Warn("quality_admission_claim_failed", "error", err)
		return
	}
	if claim == nil {
		return
	}
	result := s.executeClaim(ctx, claim)
	// 超时和停机也完成租约；结果提交与策略版本校验由仓库事务统一负责。
	saveCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer stop()
	if err := s.repo.Complete(saveCtx, claim, result); err != nil {
		slog.Warn("quality_admission_complete_failed", "account_id", claim.AccountID, "error", err)
	}
}

func (s *QualityAdmissionService) executeClaim(parent context.Context, claim *QualityAdmissionClaim) (result *QualityAdmissionResult) {
	result = &QualityAdmissionResult{Verdict: "unknown", Reason: "probe_unavailable"}
	defer func() {
		if recover() != nil {
			result = &QualityAdmissionResult{Verdict: "unknown", Reason: "probe_failed"}
		}
	}()
	if s.accounts == nil || s.slots == nil || s.runProbe == nil || s.judgeProbe == nil {
		return result
	}
	timeout := claim.Policy.TimeoutSeconds
	if timeout < 5 || timeout > 300 {
		result.Reason = "invalid_policy"
		return result
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(timeout)*time.Second)
	defer cancel()
	account, err := s.accounts.GetByID(ctx, claim.AccountID)
	if err != nil {
		result.Reason = "account_unavailable"
		return result
	}
	if reason := qualityAdmissionAccountReason(account, claim.Policy); reason != "" {
		result.Reason = reason
		return result
	}
	slot, err := s.slots.AcquireAccountSlot(ctx, account.ID, account.Mode1EffectiveConcurrency())
	if err != nil || slot == nil || !slot.Acquired {
		result.Reason = "account_capacity_unavailable"
		return result
	}
	if slot.ReleaseFunc != nil {
		defer slot.ReleaseFunc()
	}
	if !qualityAdmissionExclusiveLatest(ctx, s.accounts, account) {
		result.Reason = "exclusive_grant_unavailable"
		return result
	}
	probeCtx, authorized := authorizeExclusiveQualityProbe(ctx, s.repo, account, claim)
	if !authorized {
		result.Reason = "exclusive_probe_lease_changed"
		return result
	}
	cfg := admissionProbeConfig(claim.Policy)
	probe, err := s.runProbe(probeCtx, account.ID, claim.Policy.ModelID, cfg)
	if err != nil || probe == nil || probe.Status != "success" || ctx.Err() != nil {
		result.Reason = admissionProbeFailure(ctx, probe, err)
		return result
	}
	return s.gradeAdmissionProbe(ctx, account.ID, cfg, probe)
}

func (s *QualityAdmissionService) gradeAdmissionProbe(ctx context.Context, accountID int64, cfg *PelicanTestConfig, probe *ScheduledTestResult) *QualityAdmissionResult {
	result := &QualityAdmissionResult{Verdict: "unknown", Reason: "judge_unavailable"}
	result.Answer = probe.ResponseText
	// 判题器走正常分组路由，不能继承被测账号的原生传输限制。
	judgeCtx := context.WithValue(WithQualityProbe(ctx), nativeQualityProbeKey{}, false)
	judgment := s.judgeProbe(judgeCtx, accountID, cfg, probe.ResponseText)
	if judgment == nil || ctx.Err() != nil {
		if ctx.Err() != nil {
			result.Reason = "judge_unavailable: " + ctx.Err().Error()
		}
		return result
	}
	result.Judgment, result.Reason = judgment, judgment.Reason
	if judgment.Verdict == "correct" || judgment.Verdict == "incorrect" {
		result.Verdict = judgment.Verdict
	}
	return result
}

func admissionProbeFailure(ctx context.Context, probe *ScheduledTestResult, err error) string {
	reason := "probe_request_failed"
	switch {
	case probe != nil && strings.TrimSpace(probe.ErrorMessage) != "":
		reason = probe.ErrorMessage
	case err != nil:
		reason += ": " + err.Error()
	case ctx.Err() != nil:
		reason += ": " + ctx.Err().Error()
	case probe == nil:
		reason = "probe_empty_result"
	}
	runes := []rune(reason)
	if len(runes) > 2000 {
		reason = string(runes[:2000])
	}
	return reason
}

func admissionProbeConfig(p QualityAdmissionPolicy) *PelicanTestConfig {
	return &PelicanTestConfig{QuestionKind: "candy", Prompt: p.Prompt, ModelID: p.ModelID,
		ReasoningEffort: p.ReasoningEffort, ParallelCount: 1,
		Quality: &QualityPolicy{ExpectedAnswer: p.ExpectedAnswer, Judge: p.Judge}}
}
