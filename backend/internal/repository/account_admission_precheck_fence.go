package repository

import (
	"context"
	"encoding/json"
	"slices"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func admissionPrecheckStale() error {
	return infraerrors.Conflict("QUALITY_ADMISSION_PRECHECK_CHANGED", "质检分流规则或首次入组状态已变化，请重试")
}

func accountAdmissionPrecheck(a *service.Account) (*service.QualityAdmissionPrecheck, error) {
	if a == nil {
		return nil, nil
	}
	value, exists := a.Extra[service.QualityAdmissionPrecheckExtraKey]
	if !exists {
		return nil, nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var marker service.QualityAdmissionPrecheck
	if err = json.Unmarshal(raw, &marker); err != nil {
		return nil, admissionPrecheckStale()
	}
	if marker.RuleID <= 0 || marker.Generation <= 0 {
		return nil, admissionPrecheckStale()
	}
	return &marker, nil
}

// 有前置快照的事务必须先锁规则，再锁账号，和后台检测使用相同锁顺序。
func lockAdmissionPrecheck(ctx context.Context, exec sqlExecutor, marker *service.QualityAdmissionPrecheck) error {
	if marker == nil {
		return nil
	}
	rows, err := exec.QueryContext(ctx, `SELECT id FROM quality_admission_policy WHERE id=1 FOR UPDATE`)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		if err = rows.Err(); err != nil {
			return err
		}
		return admissionPrecheckStale()
	}
	var id int
	if err = rows.Scan(&id); err != nil {
		return err
	}
	return rows.Err()
}

func validateAdmissionPrecheck(ctx context.Context, exec sqlExecutor, marker *service.QualityAdmissionPrecheck, groups []int64) error {
	if marker == nil {
		return nil
	}
	rules, err := readAdmissionRules(ctx, exec, `AND id=$1`, marker.RuleID)
	if err != nil {
		return err
	}
	if len(rules) != 1 {
		return admissionPrecheckStale()
	}
	rule := rules[0]
	if marker.Generation != rule.Generation || !slices.Contains(groups, rule.SourceGroupID) || len(groups) < 1 || len(groups) > 2 ||
		!matchesInitialAdmission(rule, marker.OriginalGroupIDs) {
		return admissionPrecheckStale()
	}
	if len(groups) == 2 && groups[0] == groups[1] {
		return admissionPrecheckStale()
	}
	for _, id := range groups {
		if id == rule.SourceGroupID {
			continue
		}
		if !slices.Contains(marker.OriginalGroupIDs, id) {
			return admissionPrecheckStale()
		}
		rows, err := exec.QueryContext(ctx, `SELECT id FROM groups WHERE id=$1 AND exclusive_owner_user_id IS NOT NULL AND deleted_at IS NULL`, id)
		if err != nil {
			return err
		}
		exists := rows.Next()
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		if !exists {
			return admissionPrecheckStale()
		}
	}
	return nil
}

func fenceAccountAdmission(ctx context.Context, exec sqlExecutor, a *service.Account, groups []int64) (*service.QualityAdmissionPrecheck, error) {
	marker, err := accountAdmissionPrecheck(a)
	if err != nil || marker == nil {
		return marker, err
	}
	if len(a.GroupIDs) != len(groups) || len(groups) < 1 || len(groups) > 2 || !slices.Equal(a.GroupIDs, groups) {
		return nil, admissionPrecheckStale()
	}
	if len(groups) == 2 && (!service.QualityAdmissionExclusiveActive(a) || !slices.Contains(groups, service.QualityAdmissionPrivateGroupID(a))) {
		return nil, admissionPrecheckStale()
	}
	if err = lockAdmissionPrecheck(ctx, exec, marker); err != nil {
		return nil, err
	}
	if err = validateAdmissionPrecheck(ctx, exec, marker, groups); err != nil {
		return nil, err
	}
	return marker, nil
}

func persistAdmissionPrecheckCandidate(ctx context.Context, exec sqlExecutor, accountID int64, marker *service.QualityAdmissionPrecheck) error {
	if marker == nil {
		return nil
	}
	bindings, priority, err := initialAdmissionBindings(ctx, exec, accountID)
	if err != nil {
		return err
	}
	if len(bindings) < 1 || len(bindings) > 2 {
		return admissionPrecheckStale()
	}
	source := &bindings[0]
	if len(bindings) == 2 {
		rules, err := readAdmissionRules(ctx, exec, `AND id=$1`, marker.RuleID)
		if err != nil {
			return err
		}
		if len(rules) != 1 {
			return admissionPrecheckStale()
		}
		source = findAdmissionBinding(bindings, rules[0].SourceGroupID)
	}
	if source == nil {
		return admissionPrecheckStale()
	}
	membership := admissionMembership{Captured: true, Prechecked: true, Source: source,
		Original: admissionBindingsForIDs(bindings, marker.OriginalGroupIDs, priority, source.GroupID)}
	raw, err := json.Marshal(membership)
	if err != nil {
		return err
	}
	result, err := exec.ExecContext(ctx, `INSERT INTO quality_admission_candidates(account_id,rule_id,generation,status,next_check_at,membership)
		VALUES($1,$2,$3,'pending',NOW(),$4::jsonb) ON CONFLICT(account_id) DO NOTHING`, accountID, marker.RuleID, marker.Generation, string(raw))
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return admissionPrecheckStale()
	}
	return nil
}

func initialAdmissionBindings(ctx context.Context, exec sqlExecutor, id int64) ([]admissionGroupBinding, int, error) {
	rows, err := exec.QueryContext(ctx, `SELECT ag.group_id,ag.priority,ag.allowed_models,ag.created_at,a.priority
		FROM account_groups ag JOIN accounts a ON a.id=ag.account_id WHERE ag.account_id=$1 ORDER BY ag.group_id`, id)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	bindings := []admissionGroupBinding{}
	priority := 0
	for rows.Next() {
		var binding admissionGroupBinding
		var models []byte
		if err = rows.Scan(&binding.GroupID, &binding.Priority, &models, &binding.CreatedAt, &priority); err != nil {
			return nil, 0, err
		}
		binding.AllowedModels = models
		bindings = append(bindings, binding)
	}
	return bindings, priority, rows.Err()
}
