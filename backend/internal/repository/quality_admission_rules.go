package repository

import (
	"context"
	"database/sql"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func validateAdmissionRule(ctx context.Context, tx *sql.Tx, p, old *service.QualityAdmissionPolicy) error {
	if p.Enabled && (p.SourceGroupID <= 0 || p.TargetGroupID <= 0 ||
		p.SourceGroupID == p.TargetGroupID || (p.FailureMode != "original" && p.FailureMode != "group") ||
		(p.FailureMode == "group" && (p.FailureGroupID <= 0 || p.FailureGroupID == p.SourceGroupID || p.FailureGroupID == p.TargetGroupID))) {
		return infraerrors.BadRequest("QUALITY_ADMISSION_ROUTING", "请配置互不相同的待选、优选及未通过分组")
	}
	if p.Enabled || p.SourceGroupID != old.SourceGroupID || p.TargetGroupID != old.TargetGroupID ||
		p.FailureGroupID != old.FailureGroupID || p.FailureMode != old.FailureMode || p.ModelID != old.ModelID {
		ids := []int64{p.SourceGroupID, p.TargetGroupID}
		if p.FailureMode == "group" {
			ids = append(ids, p.FailureGroupID)
		}
		for _, id := range ids {
			if id <= 0 {
				continue
			}
			copy := *p
			copy.TargetGroupID = id
			if id != p.TargetGroupID {
				copy.ModelID = ""
			}
			if _, err := admissionTarget(ctx, tx, &copy); err != nil {
				return err
			}
		}
	}
	if !p.Enabled {
		return nil
	}
	rules, err := readAdmissionRules(ctx, tx, `AND id<>$1 AND config->'enabled'='true'::jsonb`, p.ID)
	if err != nil {
		return err
	}
	for _, rule := range rules {
		if rule.SourceGroupID == p.SourceGroupID {
			return infraerrors.Conflict("QUALITY_ADMISSION_SOURCE_CONFLICT", "该待选组已有启用规则")
		}
		if rule.TargetGroupID == p.TargetGroupID && rule.MaxMembers != p.MaxMembers {
			return infraerrors.Conflict("QUALITY_ADMISSION_CAPACITY_CONFLICT", "同一优选组的规则必须使用相同名额上限")
		}
	}
	return nil
}

func resetAdmissionPolicy(ctx context.Context, tx *sql.Tx, old, next *service.QualityAdmissionPolicy) error {
	if service.QualityAdmissionCriteriaChanged(*old, *next) {
		next.Generation++
		members, err := admissionCandidates(ctx, tx, `WHERE rule_id=$1 AND status IN ('admitted','failed') ORDER BY account_id`, next.ID)
		if err != nil {
			return err
		}
		for _, candidate := range members {
			if !candidate.Membership.ownsBindings() {
				continue
			}
			account, err := lockAdmissionAccount(ctx, tx, candidate.AccountID)
			if err != nil {
				return err
			}
			if err = withdrawAdmission(ctx, tx, candidate, account, "pending", "规则变更，重新检测"); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE quality_admission_candidates SET generation=$2,status='pending',
			consecutive_passes=0,attempts=0,qualified_at=NULL,admitted_at=NULL,next_check_at=NOW(),
			reason='规则变更，重新检测',updated_at=NOW() WHERE rule_id=$1 AND status<>'failed'
			AND (status<>'conflict' OR membership->'routing_pending'='true'::jsonb)`, next.ID, next.Generation)
		if err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE quality_admission_candidates SET status=CASE
			WHEN status='checking' AND membership->>'continuous_checking'='true' THEN 'admitted'
			WHEN status='checking' THEN 'pending' ELSE status END,
		next_check_at=CASE WHEN membership->>'continuous_checking'='true' THEN NULL ELSE next_check_at END,
		lease='',lease_until=NULL,membership=membership-'continuous_checking'-'continuous_attempts',updated_at=NOW()
		WHERE rule_id=$1 AND (lease<>'' OR membership ? 'continuous_checking')`, next.ID)
	return err
}

func (r *qualityAdmissionRepository) DeleteRule(ctx context.Context, id, revision int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockAdmissionRules(ctx, tx); err != nil {
		return err
	}
	rule, err := readAdmissionRule(ctx, tx, id)
	if err != nil {
		return err
	}
	if rule.Revision != revision {
		return infraerrors.Conflict("QUALITY_ADMISSION_REVISION", "规则已被修改，请刷新后重试")
	}
	if rule.Enabled {
		return infraerrors.Conflict("QUALITY_ADMISSION_DELETE_ACTIVE", "请先停用规则")
	}
	items, err := admissionCandidates(ctx, tx, `WHERE rule_id=$1`, id)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.Membership.ownsBindings() || item.Status != "failed" {
			return infraerrors.Conflict("QUALITY_ADMISSION_DELETE_PENDING", "仍有待处理账号或规则拥有的分组变更，不能删除")
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE quality_admission_rules SET deleted_at=NOW(),updated_at=NOW() WHERE id=$1`, id)
	if err != nil {
		return err
	}
	return tx.Commit()
}
