package repository

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func admissionBindingEqual(a, b admissionGroupBinding) bool {
	return a.GroupID == b.GroupID && a.Priority == b.Priority && a.CreatedAt.Equal(b.CreatedAt) &&
		admissionJSONEqual(a.AllowedModels, b.AllowedModels)
}

func admissionJSONEqual(a, b []byte) bool {
	var left, right any
	_ = json.Unmarshal(a, &left)
	_ = json.Unmarshal(b, &right)
	la, _ := json.Marshal(left)
	ra, _ := json.Marshal(right)
	return bytes.Equal(la, ra)
}

func admissionMembershipUnchanged(candidate *admissionCandidate, current []admissionGroupBinding) bool {
	target := candidate.Membership.Target
	if target == nil {
		return false
	}
	found := false
	for _, binding := range current {
		if binding.GroupID == target.GroupID {
			found = admissionBindingEqual(binding, *target)
		}
	}
	// replace 的整体关系一旦被人工增删，不再覆盖，避免撤回人工选择。
	return found && (candidate.Membership.Mode != "replace" || len(current) == 1)
}

func admitCandidate(ctx context.Context, tx *sql.Tx, candidate *admissionCandidate, account *admissionAccount, policy *service.QualityAdmissionPolicy) error {
	bindings, err := admissionBindings(ctx, tx, candidate.AccountID)
	if err != nil {
		return err
	}
	for _, binding := range bindings {
		if binding.GroupID == policy.TargetGroupID {
			admissionConflict(candidate, "目标分组关系已由其他操作建立，保留现状")
			return saveAdmissionCandidate(ctx, tx, candidate)
		}
	}
	if account.Shared && policy.MembershipMode == "append" && len(bindings) >= 50 {
		admissionConflict(candidate, "共享账号已达到 50 个分组的上限，保留现状")
		return saveAdmissionCandidate(ctx, tx, candidate)
	}
	target := &admissionGroupBinding{GroupID: policy.TargetGroupID, Priority: account.Priority}
	err = tx.QueryRowContext(ctx, `INSERT INTO account_groups(account_id,group_id,priority)
		VALUES($1,$2,$3) ON CONFLICT DO NOTHING RETURNING created_at`, candidate.AccountID, target.GroupID, target.Priority).
		Scan(&target.CreatedAt)
	if admissionNoRows(err) {
		admissionConflict(candidate, "目标分组被其他操作修改，保留现状")
		return saveAdmissionCandidate(ctx, tx, candidate)
	}
	if err != nil {
		return err
	}
	if policy.MembershipMode == "replace" {
		if err = removeAdmissionOriginals(ctx, tx, candidate.AccountID, bindings); err != nil {
			return err
		}
	}
	now := time.Now().UTC()
	candidate.Membership = admissionMembership{Mode: policy.MembershipMode, Target: target, Original: bindings}
	candidate.Status, candidate.Reason, candidate.AdmittedAt = "admitted", "连续检测达标，已加入优选组", &now
	candidate.NextCheckAt, candidate.LeaseUntil, candidate.Lease = nil, nil, ""
	ids := append(admissionBindingIDs(bindings), target.GroupID)
	if err = admissionGroupChanged(ctx, tx, candidate.AccountID, ids); err != nil {
		return err
	}
	return saveAdmissionCandidate(ctx, tx, candidate)
}

func removeAdmissionOriginals(ctx context.Context, tx *sql.Tx, accountID int64, bindings []admissionGroupBinding) error {
	for _, binding := range bindings {
		result, err := tx.ExecContext(ctx, `DELETE FROM account_groups WHERE account_id=$1 AND group_id=$2 AND created_at=$3
			AND priority=$4 AND allowed_models IS NOT DISTINCT FROM $5::jsonb`, accountID, binding.GroupID, binding.CreatedAt, binding.Priority, admissionNullableJSON(binding.AllowedModels))
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return infraerrors.Conflict("QUALITY_ADMISSION_MEMBERSHIP", "原分组被其他操作修改，请重试")
		}
	}
	return nil
}

func admissionNullableJSON(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}

func withdrawAdmission(ctx context.Context, tx *sql.Tx, candidate *admissionCandidate, account *admissionAccount, nextStatus, reason string) error {
	bindings, err := admissionBindings(ctx, tx, candidate.AccountID)
	if err != nil {
		return err
	}
	if !admissionMembershipUnchanged(candidate, bindings) {
		admissionConflict(candidate, "入选后分组被人工修改，停止自动操作，请人工处理恢复")
		return saveAdmissionCandidate(ctx, tx, candidate)
	}
	if candidate.Membership.Mode == "replace" {
		if err = restoreAdmissionOriginals(ctx, tx, candidate, account); err != nil {
			return err
		}
	}
	target := candidate.Membership.Target
	result, err := tx.ExecContext(ctx, `DELETE FROM account_groups WHERE account_id=$1 AND group_id=$2 AND created_at=$3
		AND priority=$4 AND allowed_models IS NOT DISTINCT FROM $5::jsonb`, candidate.AccountID, target.GroupID, target.CreatedAt, target.Priority, admissionNullableJSON(target.AllowedModels))
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return infraerrors.Conflict("QUALITY_ADMISSION_MEMBERSHIP", "目标分组被其他操作修改，请重试")
	}
	ids := append(admissionBindingIDs(candidate.Membership.Original), target.GroupID)
	if err = admissionGroupChanged(ctx, tx, candidate.AccountID, ids); err != nil {
		return err
	}
	candidate.Membership, candidate.AdmittedAt = admissionMembership{}, nil
	candidate.Status, candidate.Reason = nextStatus, reason
	return saveAdmissionCandidate(ctx, tx, candidate)
}

func restoreAdmissionOriginals(ctx context.Context, tx *sql.Tx, candidate *admissionCandidate, account *admissionAccount) error {
	for _, binding := range candidate.Membership.Original {
		var valid bool
		err := tx.QueryRowContext(ctx, `SELECT platform=$2 AND status='active'
			AND (NOT require_oauth_only OR $3='oauth')
			FROM groups WHERE id=$1 AND deleted_at IS NULL FOR SHARE`, binding.GroupID, account.Platform, account.Type).
			Scan(&valid)
		if err != nil && !admissionNoRows(err) {
			return err
		}
		if !valid {
			return infraerrors.BadRequest("QUALITY_ADMISSION_RESTORE_GROUP", "原分组已删除、停用或不兼容，无法自动恢复")
		}
	}
	for _, binding := range candidate.Membership.Original {
		// 只恢复规则移除的历史关系，保持优先级、模型限制与关系创建时间。
		result, err := tx.ExecContext(ctx, `INSERT INTO account_groups(account_id,group_id,priority,allowed_models,created_at)
			VALUES($1,$2,$3,$4::jsonb,$5) ON CONFLICT DO NOTHING`, candidate.AccountID, binding.GroupID, binding.Priority,
			admissionNullableJSON(binding.AllowedModels), binding.CreatedAt)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return infraerrors.Conflict("QUALITY_ADMISSION_MEMBERSHIP", "原分组被其他操作建立，无法自动恢复")
		}
	}
	return nil
}
