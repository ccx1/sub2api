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
	policy, err := readAdmissionPolicy(ctx, tx, true)
	if err != nil {
		return nil, err
	}
	if !policy.Enabled {
		return nil, tx.Commit()
	}
	group, err := admissionTarget(ctx, tx, policy)
	if errors.Is(err, admissionInvalidGroup()) {
		return nil, tx.Commit()
	}
	if err != nil {
		return nil, err
	}
	candidates, err := admissionCandidates(ctx, tx, `WHERE generation=$1 AND
		((status IN ('pending','ineligible') AND (next_check_at IS NULL OR next_check_at<=NOW()))
		OR (status='checking' AND lease_until<=NOW())) ORDER BY next_check_at NULLS FIRST,account_id LIMIT 64`, policy.Generation)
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
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return claim, nil
}

func claimAdmissionCandidate(ctx context.Context, tx *sql.Tx, candidate *admissionCandidate, policy *service.QualityAdmissionPolicy, group *service.Group) (*service.QualityAdmissionClaim, error) {
	if candidate.Attempts >= policy.MaxAttempts {
		candidate.Status, candidate.Reason, candidate.NextCheckAt = "failed", "已达到最大检测次数", nil
		candidate.Lease, candidate.LeaseUntil = "", nil
		return nil, saveAdmissionCandidate(ctx, tx, candidate)
	}
	account, err := lockAdmissionAccount(ctx, tx, candidate.AccountID)
	if err != nil {
		return nil, err
	}
	if !admissionGroupAllowsAccount(account, group, policy) {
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

func (r *qualityAdmissionRepository) Complete(ctx context.Context, claim *service.QualityAdmissionClaim, result *service.QualityAdmissionResult) error {
	if claim == nil || result == nil {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	policy, err := readAdmissionPolicy(ctx, tx, true)
	if err != nil {
		return err
	}
	if !policy.Enabled || policy.Revision != claim.Policy.Revision || policy.Generation != claim.Policy.Generation {
		return tx.Commit()
	}
	items, err := admissionCandidates(ctx, tx, `WHERE account_id=$1`, claim.AccountID)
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
	group, err := admissionTarget(ctx, tx, policy)
	if err != nil && !errors.Is(err, admissionInvalidGroup()) {
		return err
	}
	if group == nil || !admissionGroupAllowsAccount(account, group, policy) {
		resetAdmissionQualification(candidate, "检测期间账号或分组条件变化，结果未采纳")
		candidate.Status = "ineligible"
	} else {
		applyAdmissionResult(candidate, policy, result)
	}
	if err = saveAdmissionCandidate(ctx, tx, candidate); err != nil {
		return err
	}
	if err = saveAdmissionResult(ctx, tx, candidate.AccountID, result); err != nil {
		return err
	}
	return tx.Commit()
}

func admissionLeaseMatches(candidate *admissionCandidate, claim *service.QualityAdmissionClaim) bool {
	return candidate.Status == "checking" && candidate.Lease != "" && candidate.Lease == claim.Lease &&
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
		candidate.Reason = "已达到最大检测次数，保留原分组：" + candidate.Reason
	}
}

func saveAdmissionResult(ctx context.Context, tx *sql.Tx, accountID int64, result *service.QualityAdmissionResult) error {
	stored := map[string]any{"verdict": result.Verdict, "reason": admissionTruncate(result.Reason, 2000), "answer": admissionTruncate(result.Answer, 16000)}
	raw, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE quality_admission_candidates SET last_result=$2::jsonb WHERE account_id=$1`, accountID, string(raw))
	return err
}

func admissionTruncate(value string, limit int) string {
	runes := []rune(value)
	if len(runes) > limit {
		return string(runes[:limit])
	}
	return value
}
