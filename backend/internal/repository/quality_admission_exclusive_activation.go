package repository

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// 调用方先持有质检规则锁及账号锁；激活与私有绑定、待选绑定、旧租约失效同事务完成。
func reconcileExclusiveQualityAdmission(ctx context.Context, exec sqlExecutor, account *service.Account, privateGroupID int64) error {
	conflict, err := cleanupExclusiveQualityAdmission(ctx, exec, account.ID)
	if err != nil {
		return err
	}
	rule, err := exclusiveAdmissionRule(ctx, exec, account)
	if err != nil {
		return err
	}
	ids := []int64{privateGroupID}
	status := "unconfigured"
	if conflict {
		rule, status = nil, "conflict"
	} else if rule != nil {
		ids = append(ids, rule.SourceGroupID)
		status = "pending"
	}
	if !conflict {
		if _, err = exec.ExecContext(ctx, `DELETE FROM account_groups WHERE account_id=$1 AND NOT(group_id=ANY($2::bigint[]))`, account.ID, pq.Array(ids)); err != nil {
			return err
		}
	}
	for _, id := range ids {
		if _, err = exec.ExecContext(ctx, `INSERT INTO account_groups(account_id,group_id,priority,created_at)
			VALUES($1,$2,$3,NOW()) ON CONFLICT DO NOTHING`, account.ID, id, account.Priority); err != nil {
			return err
		}
	}
	if _, err = exec.ExecContext(ctx, `UPDATE accounts SET extra=(extra-'quality_admission_precheck')
		||jsonb_build_object('exclusive_quality_status',$2::text) WHERE id=$1`, account.ID, status); err != nil {
		return err
	}
	account.Extra["exclusive_quality_status"] = status
	bindings, _, err := initialAdmissionBindings(ctx, exec, account.ID)
	if err != nil {
		return err
	}
	account.GroupIDs = admissionBindingIDs(bindings)
	if rule == nil {
		return nil
	}
	membership := admissionMembership{Captured: true, Prechecked: true,
		Source:   findAdmissionBinding(bindings, rule.SourceGroupID),
		Original: admissionBindingsForIDs(bindings, []int64{privateGroupID}, account.Priority, 0)}
	raw, err := json.Marshal(membership)
	if err != nil {
		return err
	}
	_, err = exec.ExecContext(ctx, `INSERT INTO quality_admission_candidates(account_id,rule_id,generation,status,next_check_at,membership)
		VALUES($1,$2,$3,'pending',NOW(),$4::jsonb) ON CONFLICT(account_id) DO UPDATE SET
		rule_id=$2,generation=$3,status='pending',consecutive_passes=0,attempts=0,reason='',
		last_checked_at=NULL,next_check_at=NOW(),qualified_at=NULL,admitted_at=NULL,lease='',
		lease_revision=quality_admission_candidates.lease_revision+1,lease_until=NULL,membership=$4::jsonb,updated_at=NOW()`,
		account.ID, rule.ID, rule.Generation, string(raw))
	return err
}

func exclusiveAdmissionRule(ctx context.Context, exec sqlExecutor, account *service.Account) (*service.QualityAdmissionPolicy, error) {
	rows, err := exec.QueryContext(ctx, `SELECT config FROM exclusive_hosting_settings WHERE id=1`)
	if err != nil {
		return nil, err
	}
	var raw []byte
	if rows.Next() {
		err = rows.Scan(&raw)
	}
	rowsErr := rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if rowsErr != nil {
		return nil, rowsErr
	}
	var settings service.ExclusiveHostingSettings
	if len(raw) == 0 {
		return nil, nil
	}
	if err = json.Unmarshal(raw, &settings); err != nil {
		return nil, err
	}
	rules := settings.QualityRuleIDs[account.Platform]
	id := rules[service.SharedPoolOverviewTierForAccount(account)]
	if id == 0 {
		id = rules["*"]
	}
	if id <= 0 {
		return nil, nil
	}
	found, err := readAdmissionRules(ctx, exec, `AND id=$1`, id)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	rule := found[0]
	if !rule.Enabled || rule.SourceGroupID <= 0 || !service.QualityAdmissionSupportsNativeProbe(account, rule.ModelID) || slices.Contains([]int64{rule.SourceGroupID, rule.TargetGroupID, rule.FailureGroupID}, service.QualityAdmissionPrivateGroupID(account)) {
		return nil, nil
	}
	valid, err := exclusiveAdmissionGroupsAvailable(ctx, exec, account, rule)
	if err != nil || !valid {
		return nil, err
	}
	return &rule, nil
}

func exclusiveAdmissionGroupsAvailable(ctx context.Context, exec sqlExecutor, a *service.Account, rule service.QualityAdmissionPolicy) (bool, error) {
	ids := []int64{rule.SourceGroupID, rule.TargetGroupID}
	if rule.FailureMode == "group" {
		ids = append(ids, rule.FailureGroupID)
	}
	rows, err := exec.QueryContext(ctx, `SELECT id FROM groups WHERE id=ANY($1::bigint[]) AND deleted_at IS NULL
		AND status='active' AND platform=$2 AND subscription_type='standard' AND exclusive_owner_user_id IS NULL
		AND (NOT require_oauth_only OR $3='oauth')`, pq.Array(ids), a.Platform, a.Type)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	found := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return false, err
		}
		found[id] = true
	}
	if err = rows.Err(); err != nil {
		return false, err
	}
	for _, id := range ids {
		if !found[id] {
			return false, nil
		}
	}
	return true, nil
}

// 只撤销质检持有的阶段关系，不触碰号主私有组，也不写账号运行状态。
func finishExclusiveQualityAdmission(ctx context.Context, exec sqlExecutor, accountID int64) error {
	_, err := cleanupExclusiveQualityAdmission(ctx, exec, accountID)
	return err
}

func cleanupExclusiveQualityAdmission(ctx context.Context, exec sqlExecutor, accountID int64) (bool, error) {
	candidates, err := admissionCandidates(ctx, exec, `WHERE account_id=$1`, accountID)
	if err != nil {
		return false, err
	}
	if len(candidates) == 0 {
		return false, nil
	}
	m := candidates[0].Membership
	owned := append([]admissionGroupBinding(nil), m.Added...)
	for _, binding := range []*admissionGroupBinding{m.Source, m.Target} {
		if binding != nil && findAdmissionBinding(owned, binding.GroupID) == nil {
			owned = append(owned, *binding)
		}
	}
	current, _, err := initialAdmissionBindings(ctx, exec, accountID)
	if err != nil {
		return false, err
	}
	conflict := candidates[0].Status == "conflict"
	for _, binding := range owned {
		actual := findAdmissionBinding(current, binding.GroupID)
		if actual == nil {
			continue
		}
		if !admissionBindingEqual(*actual, binding) {
			conflict = true
			continue
		}
		if err = removeExclusiveOwnedBinding(ctx, exec, accountID, binding); err != nil {
			return false, err
		}
	}
	_, err = exec.ExecContext(ctx, `UPDATE quality_admission_candidates SET status=CASE WHEN $2 THEN 'conflict' ELSE 'ineligible' END,
		consecutive_passes=0,attempts=0,qualified_at=NULL,admitted_at=NULL,next_check_at=NULL,
		lease='',lease_until=NULL,lease_revision=lease_revision+1,
		membership=CASE WHEN $2 THEN membership||'{"routing_pending":false}'::jsonb ELSE '{}'::jsonb END,
		reason=CASE WHEN $2 THEN '独享权益变化；分组被人工修改，保留冲突快照并停止自动分流' ELSE '独享权益变化，等待重新激活' END,
		updated_at=NOW() WHERE account_id=$1`, accountID, conflict)
	return conflict, err
}

func removeExclusiveOwnedBinding(ctx context.Context, exec sqlExecutor, accountID int64, binding admissionGroupBinding) error {
	_, err := exec.ExecContext(ctx, `DELETE FROM account_groups ag USING groups g
		WHERE ag.account_id=$1 AND ag.group_id=$2 AND ag.created_at=$3 AND ag.priority=$4
		AND ag.allowed_models IS NOT DISTINCT FROM $5::jsonb AND g.id=ag.group_id
		AND g.exclusive_owner_user_id IS NULL`, accountID, binding.GroupID, binding.CreatedAt,
		binding.Priority, admissionNullableJSON(binding.AllowedModels))
	return err
}
