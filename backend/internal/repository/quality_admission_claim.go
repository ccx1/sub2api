package repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *qualityAdmissionRepository) Claim(ctx context.Context) (*service.QualityAdmissionClaim, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = lockAdmissionRules(ctx, tx); err != nil {
		return nil, err
	}
	rules, err := readAdmissionRules(ctx, tx, `AND config->'enabled'='true'::jsonb ORDER BY id`)
	if err != nil {
		return nil, err
	}
	var claim *service.QualityAdmissionClaim
	for i := range rules {
		claim, err = claimAdmissionRule(ctx, tx, &rules[i])
		if err != nil {
			return nil, err
		}
		if claim != nil {
			break
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return claim, nil
}

func claimAdmissionRule(ctx context.Context, tx *sql.Tx, policy *service.QualityAdmissionPolicy) (*service.QualityAdmissionClaim, error) {
	group, err := admissionTarget(ctx, tx, policy)
	if err != nil && !errors.Is(err, admissionInvalidGroup()) {
		return nil, err
	}
	where := `WHERE rule_id=$2 AND generation=$1 AND
		((status IN ('pending','ineligible') AND (next_check_at IS NULL OR next_check_at<=NOW()))
		OR (status='conflict' AND membership->'routing_pending'='true'::jsonb AND next_check_at<=NOW())
		OR (status='checking' AND lease_until<=NOW())`
	if policy.ContinuousCheckEnabled {
		where += ` OR (status='admitted' AND (next_check_at IS NULL OR next_check_at<=NOW()))`
	}
	where += `) ORDER BY next_check_at NULLS FIRST,account_id LIMIT 64`
	candidates, err := admissionCandidates(ctx, tx, where, policy.Generation, policy.ID)
	if err != nil {
		return nil, err
	}
	var claim *service.QualityAdmissionClaim
	for _, candidate := range candidates {
		claim, err = claimAdmissionCandidate(ctx, tx, candidate, policy, group)
		if err != nil {
			return nil, err
		}
		if claim != nil {
			break
		}
	}
	return claim, nil
}

func claimAdmissionCandidate(ctx context.Context, tx *sql.Tx, candidate *admissionCandidate, policy *service.QualityAdmissionPolicy, group *service.Group) (*service.QualityAdmissionClaim, error) {
	account, err := lockAdmissionAccount(ctx, tx, candidate.AccountID)
	if err != nil {
		return nil, err
	}
	present := candidate.Status == "admitted" || candidate.Membership.ContinuousChecking
	if !present {
		present, err = prepareAdmissionCandidate(ctx, tx, candidate, account, policy)
		if err != nil {
			return nil, err
		}
	}
	if !present {
		return nil, saveAdmissionCandidate(ctx, tx, candidate)
	}
	if policy.ContinuousCheckEnabled && (candidate.Status == "admitted" || candidate.Membership.ContinuousChecking) {
		return claimContinuousAdmissionCandidate(ctx, tx, candidate, policy, group, account)
	}
	if candidate.Attempts >= policy.MaxAttempts && account.eligible(policy) {
		candidate.Reason = "已达到最大检测次数，检测未完成"
		return nil, routeAdmissionFailure(ctx, tx, candidate, account, policy)
	}
	eligible := false
	if group != nil {
		eligible, err = admissionGroupEligible(ctx, tx, account, group, policy)
		if err != nil {
			return nil, err
		}
	}
	if !eligible {
		candidate.Status, candidate.Reason, candidate.ConsecutivePasses = "ineligible", "账号暂不符合原生检测条件，等待恢复", 0
		next := time.Now().Add(time.Duration(policy.IntervalSeconds) * time.Second)
		candidate.NextCheckAt, candidate.Lease, candidate.LeaseUntil = &next, "", nil
		return nil, saveAdmissionCandidate(ctx, tx, candidate)
	}
	// 租约包含检测与独立判题预算，崩溃的尝试也计入总次数，防止无限重跑。
	until := time.Now().Add(time.Duration(policy.TimeoutSeconds*2+120) * time.Second)
	candidate.Lease, candidate.LeaseRevision, candidate.LeaseUntil = rand.Text(), policy.Revision, &until
	candidate.Status, candidate.Reason = "checking", "正在检测账号自身能力"
	candidate.Attempts++
	if err = saveAdmissionCandidate(ctx, tx, candidate); err != nil {
		return nil, err
	}
	return &service.QualityAdmissionClaim{AccountID: candidate.AccountID, Lease: candidate.Lease, Policy: *policy}, nil
}

func claimContinuousAdmissionCandidate(ctx context.Context, tx *sql.Tx, candidate *admissionCandidate, policy *service.QualityAdmissionPolicy, group *service.Group, account *admissionAccount) (*service.QualityAdmissionClaim, error) {
	if !account.Authorized || account.DeletedAt != nil {
		if err := withdrawContinuousAdmission(ctx, tx, candidate, account, "pending", "共享账号授权或所有者状态已失效，已退回待选组"); err != nil {
			return nil, err
		}
		next := time.Now().UTC().Add(time.Duration(policy.IntervalSeconds) * time.Second)
		candidate.NextCheckAt = &next
		return nil, saveAdmissionCandidate(ctx, tx, candidate)
	}
	if !account.eligible(policy) {
		if err := withdrawContinuousAdmission(ctx, tx, candidate, account, "pending", "账号当前不可调度，已退回待选组"); err != nil {
			return nil, err
		}
		next := time.Now().UTC().Add(time.Duration(policy.IntervalSeconds) * time.Second)
		candidate.NextCheckAt = &next
		return nil, saveAdmissionCandidate(ctx, tx, candidate)
	}
	if group == nil {
		// A temporarily unavailable target group is an operator/configuration issue;
		// keep the account admitted and retry later instead of silently downgrading it.
		next := time.Now().UTC().Add(continuousAdmissionInterval(*policy))
		candidate.NextCheckAt, candidate.Reason = &next, "优选组暂不可用，等待恢复"
		candidate.Lease, candidate.LeaseUntil = "", nil
		candidate.Membership.ContinuousChecking = false
		return nil, saveAdmissionCandidate(ctx, tx, candidate)
	}
	eligible, err := admissionGroupEligible(ctx, tx, account, group, policy)
	if err != nil {
		return nil, err
	}
	if !eligible {
		if err = withdrawContinuousAdmission(ctx, tx, candidate, account, "pending", "账号暂不符合优选组条件，已退回待选组"); err != nil {
			return nil, err
		}
		next := time.Now().UTC().Add(time.Duration(policy.IntervalSeconds) * time.Second)
		candidate.NextCheckAt = &next
		return nil, saveAdmissionCandidate(ctx, tx, candidate)
	}
	if policy.ContinuousMaxAttempts > 0 && candidate.Membership.ContinuousAttempts >= policy.ContinuousMaxAttempts {
		candidate.Membership.ContinuousAttempts = 0
		candidate.Membership.ContinuousChecking = false
		next := time.Now().UTC().Add(continuousAdmissionInterval(*policy))
		candidate.NextCheckAt, candidate.Reason = &next, "持续质检达到本轮次数上限，等待下一轮"
		return nil, saveAdmissionCandidate(ctx, tx, candidate)
	}
	until := time.Now().UTC().Add(time.Duration(policy.TimeoutSeconds*2+120) * time.Second)
	candidate.Lease, candidate.LeaseRevision, candidate.LeaseUntil = rand.Text(), policy.Revision, &until
	candidate.Membership.ContinuousChecking = true
	candidate.Membership.ContinuousAttempts++
	candidate.NextCheckAt = nil
	candidate.Status, candidate.Reason = "checking", "正在持续检测优选账号"
	if err = saveAdmissionCandidate(ctx, tx, candidate); err != nil {
		return nil, err
	}
	return &service.QualityAdmissionClaim{AccountID: candidate.AccountID, Lease: candidate.Lease, Policy: *policy}, nil
}

func continuousAdmissionInterval(policy service.QualityAdmissionPolicy) time.Duration {
	seconds := policy.ContinuousCheckIntervalSeconds
	if seconds < 60 {
		seconds = 60
	}
	return time.Duration(seconds) * time.Second
}

func applyContinuousAdmissionResult(ctx context.Context, tx *sql.Tx, candidate *admissionCandidate, policy *service.QualityAdmissionPolicy, result *service.QualityAdmissionResult) error {
	now := time.Now().UTC()
	candidate.LastCheckedAt = &now
	candidate.Lease, candidate.LeaseUntil = "", nil
	candidate.Membership.ContinuousChecking = false
	switch result.Verdict {
	case "correct":
		next := now.Add(continuousAdmissionInterval(*policy))
		candidate.Status, candidate.NextCheckAt = "admitted", &next
		candidate.Membership.ContinuousAttempts = 0
		candidate.Reason = "优选账号持续质检通过"
	case "unknown":
		next := now.Add(continuousAdmissionInterval(*policy))
		candidate.Status, candidate.NextCheckAt = "admitted", &next
		candidate.Reason = admissionTruncate(result.Reason, 2000)
	default:
		next := now.Add(continuousAdmissionInterval(*policy))
		candidate.Status, candidate.NextCheckAt = "admitted", &next
		candidate.Reason = admissionTruncate(result.Reason, 2000)
	}
	return nil
}

func (r *qualityAdmissionRepository) Complete(ctx context.Context, claim *service.QualityAdmissionClaim, result *service.QualityAdmissionResult) error {
	if claim == nil || result == nil {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockAdmissionRules(ctx, tx); err != nil {
		return err
	}
	policy, err := readAdmissionRule(ctx, tx, claim.Policy.ID)
	if err != nil {
		return err
	}
	if !policy.Enabled || policy.Revision != claim.Policy.Revision || policy.Generation != claim.Policy.Generation {
		return tx.Commit()
	}
	items, err := admissionCandidates(ctx, tx, `WHERE account_id=$1 AND rule_id=$2`, claim.AccountID, policy.ID)
	if err != nil {
		return err
	}
	if len(items) == 0 || !admissionLeaseMatches(items[0], claim) {
		return tx.Commit()
	}
	candidate := items[0]
	account, err := lockAdmissionAccount(ctx, tx, candidate.AccountID)
	if err != nil {
		return err
	}
	present := candidate.Status == "admitted" || candidate.Membership.ContinuousChecking
	if !present {
		present, err = prepareAdmissionCandidate(ctx, tx, candidate, account, policy)
		if err != nil {
			return err
		}
	}
	if !present {
		if err = saveAdmissionCandidate(ctx, tx, candidate); err != nil {
			return err
		}
		return tx.Commit()
	}
	group, err := admissionTarget(ctx, tx, policy)
	if err != nil && !errors.Is(err, admissionInvalidGroup()) {
		return err
	}
	eligible := false
	if group != nil {
		eligible, err = admissionGroupEligible(ctx, tx, account, group, policy)
		if err != nil {
			return err
		}
	}
	if candidate.Membership.ContinuousChecking {
		switch {
		case group == nil:
			candidate.Membership.ContinuousChecking = false
			candidate.Lease, candidate.LeaseUntil = "", nil
			next := time.Now().UTC().Add(continuousAdmissionInterval(*policy))
			candidate.Status, candidate.NextCheckAt = "admitted", &next
			candidate.Reason = "优选组暂不可用，持续质检稍后重试"
		case !eligible:
			if err = withdrawContinuousAdmission(ctx, tx, candidate, account, "pending", "账号或优选组条件变化，已退回待选组"); err != nil {
				return err
			}
			next := time.Now().UTC().Add(time.Duration(policy.IntervalSeconds) * time.Second)
			candidate.NextCheckAt = &next
		case result.Verdict == "incorrect":
			if err = withdrawContinuousAdmission(ctx, tx, candidate, account, "pending", "持续质检未通过，已退回待选组"); err != nil {
				return err
			}
			next := time.Now().UTC().Add(time.Duration(policy.IntervalSeconds) * time.Second)
			candidate.NextCheckAt = &next
		case result.Verdict == "correct" || result.Verdict == "unknown":
			if err = applyContinuousAdmissionResult(ctx, tx, candidate, policy, result); err != nil {
				return err
			}
		default:
			if err = applyContinuousAdmissionResult(ctx, tx, candidate, policy, &service.QualityAdmissionResult{Verdict: "unknown", Reason: result.Reason}); err != nil {
				return err
			}
		}
	} else if !eligible {
		resetAdmissionQualification(candidate, "检测期间账号或分组条件变化，结果未采纳")
		candidate.Status = "ineligible"
	} else {
		applyAdmissionResult(candidate, policy, result)
		if candidate.Status == "failed" {
			if err = routeAdmissionFailure(ctx, tx, candidate, account, policy); err != nil {
				return err
			}
		}
	}
	if err = saveAdmissionCandidate(ctx, tx, candidate); err != nil {
		return err
	}
	if err = saveAdmissionResult(ctx, tx, candidate, result); err != nil {
		return err
	}
	return tx.Commit()
}

func admissionLeaseMatches(candidate *admissionCandidate, claim *service.QualityAdmissionClaim) bool {
	return candidate.Status == "checking" && candidate.Lease != "" && candidate.Lease == claim.Lease &&
		candidate.RuleID == claim.Policy.ID &&
		candidate.LeaseRevision == claim.Policy.Revision && candidate.Generation == claim.Policy.Generation &&
		candidate.LeaseUntil != nil && time.Now().Before(*candidate.LeaseUntil)
}

func applyAdmissionResult(candidate *admissionCandidate, policy *service.QualityAdmissionPolicy, result *service.QualityAdmissionResult) {
	now := time.Now().UTC()
	next := now.Add(time.Duration(policy.IntervalSeconds) * time.Second)
	candidate.LastCheckedAt, candidate.NextCheckAt = &now, &next
	candidate.Lease, candidate.LeaseUntil, candidate.Status = "", nil, "pending"
	candidate.Reason = admissionTruncate(result.Reason, 2000)
	switch result.Verdict {
	case "correct":
		candidate.ConsecutivePasses++
	case "incorrect":
		candidate.ConsecutivePasses = 0
	}
	if candidate.ConsecutivePasses >= policy.RequiredPasses {
		candidate.Status, candidate.QualifiedAt, candidate.NextCheckAt = "standby", &now, nil
		candidate.Reason = "连续检测达标，等待分组空位"
	} else if candidate.Attempts >= policy.MaxAttempts {
		candidate.Status, candidate.NextCheckAt = "failed", nil
		candidate.Reason = "已达到最大检测次数，未达标或检测未完成：" + candidate.Reason
	}
}

func saveAdmissionResult(ctx context.Context, tx *sql.Tx, candidate *admissionCandidate, result *service.QualityAdmissionResult) error {
	stored := map[string]any{"verdict": result.Verdict, "reason": admissionTruncate(result.Reason, 2000), "answer": admissionTruncate(result.Answer, 16000)}
	raw, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE quality_admission_candidates SET last_result=$2::jsonb WHERE account_id=$1 AND rule_id=$3`, candidate.AccountID, string(raw), candidate.RuleID)
	return err
}

func admissionTruncate(value string, limit int) string {
	runes := []rune(value)
	if len(runes) > limit {
		return string(runes[:limit])
	}
	return value
}
