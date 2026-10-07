package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *qualityAdmissionRepository) Reconcile(ctx context.Context) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	policy, err := readAdmissionPolicy(ctx, tx, true)
	if err != nil {
		return err
	}
	if !policy.Enabled {
		return tx.Commit()
	}
	if err = discoverAdmissionAccounts(ctx, tx, policy); err != nil {
		return err
	}
	group, err := admissionTarget(ctx, tx, policy)
	if err != nil && !errors.Is(err, admissionInvalidGroup()) {
		return err
	}
	if err = reconcileAdmissionMembers(ctx, tx, policy, group); err != nil {
		return err
	}
	if group != nil {
		if err = fillAdmissionVacancies(ctx, tx, policy, group); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func reconcileAdmissionMembers(ctx context.Context, tx *sql.Tx, policy *service.QualityAdmissionPolicy, group *service.Group) error {
	members, err := admissionCandidates(ctx, tx, `WHERE status='admitted' ORDER BY admitted_at DESC,account_id DESC`)
	if err != nil {
		return err
	}
	count, err := admissionMemberCount(ctx, tx, policy)
	if err != nil {
		return err
	}
	for _, candidate := range members {
		account, err := lockAdmissionAccount(ctx, tx, candidate.AccountID)
		if err != nil {
			return err
		}
		bindings, err := admissionBindings(ctx, tx, candidate.AccountID)
		if err != nil {
			return err
		}
		if !admissionMembershipUnchanged(candidate, bindings) {
			admissionConflict(candidate, "入选后分组被人工修改，停止自动操作，请人工处理恢复")
			if err = saveAdmissionCandidate(ctx, tx, candidate); err != nil {
				return err
			}
			continue
		}
		status, reason := "", ""
		if group == nil || !admissionGroupAllowsAccount(account, group, policy) {
			status, reason = "ineligible", "账号或目标组不可用，退出后重新检测"
			candidate.ConsecutivePasses, candidate.Attempts, candidate.QualifiedAt = 0, 0, nil
			next := time.Now().Add(time.Duration(policy.IntervalSeconds) * time.Second)
			candidate.NextCheckAt = &next
		} else if count > policy.MaxMembers {
			status, reason = "standby", "优选名额已调低，退回候补"
		}
		if status == "" {
			continue
		}
		if err = withdrawAdmission(ctx, tx, candidate, account, status, reason); err != nil {
			if infraerrors.Reason(err) != "QUALITY_ADMISSION_RESTORE_GROUP" {
				return err
			}
			admissionConflict(candidate, "原分组无法恢复，保留当前关系，请人工处理")
			if err = saveAdmissionCandidate(ctx, tx, candidate); err != nil {
				return err
			}
		}
		if candidate.Status != "conflict" {
			count, err = admissionMemberCount(ctx, tx, policy)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func fillAdmissionVacancies(ctx context.Context, tx *sql.Tx, policy *service.QualityAdmissionPolicy, group *service.Group) error {
	candidates, err := admissionCandidates(ctx, tx, `WHERE status='standby' ORDER BY qualified_at,account_id`)
	if err != nil {
		return err
	}
	count, err := admissionMemberCount(ctx, tx, policy)
	if err != nil {
		return err
	}
	for _, candidate := range candidates {
		if candidate.QualifiedAt == nil || time.Since(*candidate.QualifiedAt) > time.Duration(policy.StandbyTTLSeconds)*time.Second {
			resetAdmissionQualification(candidate, "候补资格过期，重新检测")
			if err = saveAdmissionCandidate(ctx, tx, candidate); err != nil {
				return err
			}
			continue
		}
		if count >= policy.MaxMembers {
			candidate.Reason = "优选组名额已满（含人工成员），等待空位"
			if err = saveAdmissionCandidate(ctx, tx, candidate); err != nil {
				return err
			}
			continue
		}
		account, err := lockAdmissionAccount(ctx, tx, candidate.AccountID)
		if err != nil {
			return err
		}
		if !admissionGroupAllowsAccount(account, group, policy) {
			resetAdmissionQualification(candidate, "账号暂不符合入组条件，等待恢复后重新检测")
			candidate.Status = "ineligible"
			if err = saveAdmissionCandidate(ctx, tx, candidate); err != nil {
				return err
			}
			continue
		}
		if err = admitCandidate(ctx, tx, candidate, account, policy); err != nil {
			return err
		}
		if candidate.Status == "admitted" {
			count++
		}
	}
	return nil
}

func resetAdmissionQualification(candidate *admissionCandidate, reason string) {
	now := time.Now().UTC()
	candidate.Status, candidate.Reason = "pending", reason
	candidate.ConsecutivePasses, candidate.Attempts, candidate.QualifiedAt = 0, 0, nil
	candidate.NextCheckAt, candidate.Lease, candidate.LeaseUntil = &now, "", nil
}
