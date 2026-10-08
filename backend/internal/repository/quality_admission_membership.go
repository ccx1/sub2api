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
	return a.GroupID == b.GroupID && a.Priority == b.Priority && a.CreatedAt.Equal(b.CreatedAt) && admissionJSONEqual(a.AllowedModels, b.AllowedModels)
}

func admissionJSONEqual(a, b []byte) bool {
	var left, right any
	_ = json.Unmarshal(a, &left)
	_ = json.Unmarshal(b, &right)
	la, _ := json.Marshal(left)
	ra, _ := json.Marshal(right)
	return bytes.Equal(la, ra)
}

func admissionMembershipUnchanged(c *admissionCandidate, current []admissionGroupBinding) bool {
	m := c.Membership
	if !m.Captured && m.Target != nil {
		binding := findAdmissionBinding(current, m.Target.GroupID)
		return binding != nil && admissionBindingEqual(*binding, *m.Target) && (m.Mode != "replace" || len(current) == 1)
	}
	if !m.ownsBindings() {
		return false
	}
	for _, added := range m.Added {
		binding := findAdmissionBinding(current, added.GroupID)
		if binding == nil || !admissionBindingEqual(*binding, added) {
			return false
		}
	}
	for _, removed := range m.Removed {
		if findAdmissionBinding(current, removed.GroupID) != nil {
			return false
		}
	}
	if m.Mode == "replace" {
		if len(current) != len(m.After) {
			return false
		}
		for _, binding := range m.After {
			actual := findAdmissionBinding(current, binding.GroupID)
			if actual == nil || !admissionBindingEqual(*actual, binding) {
				return false
			}
		}
	}
	return true
}

func admitCandidate(ctx context.Context, tx *sql.Tx, c *admissionCandidate, a *admissionAccount, p *service.QualityAdmissionPolicy) error {
	current, err := admissionBindings(ctx, tx, c.AccountID)
	if err != nil {
		return err
	}
	if findAdmissionBinding(current, p.TargetGroupID) != nil {
		admissionConflict(c, "目标分组已由其他操作建立，保留现状")
		return saveAdmissionCandidate(ctx, tx, c)
	}
	desired := admissionBindingsForIDs(current, []int64{p.TargetGroupID}, a.Priority, p.SourceGroupID)
	if p.MembershipMode == "append" {
		desired = mergeAdmissionBindings(admissionWithoutSource(current, p.SourceGroupID), desired)
		if c.Membership.Prechecked {
			desired = mergeAdmissionBindings(admissionWithoutSource(c.Membership.Original, p.SourceGroupID), desired)
		}
	}
	desired = preserveAdmissionPrivate(a, current, desired)
	if err = validateAdmissionDestinations(ctx, tx, a, p, desired); err != nil {
		if infraerrors.Code(err) != 400 {
			return err
		}
		admissionConflict(c, "入组目标不兼容："+infraerrors.Message(err))
		return saveAdmissionCandidate(ctx, tx, c)
	}
	if err = applyAdmissionBindings(ctx, tx, c, current, desired, p.MembershipMode); err != nil {
		return err
	}
	now := time.Now().UTC()
	c.Status, c.Reason, c.AdmittedAt = "admitted", "连续检测达标，已加入优选组", &now
	c.NextCheckAt, c.LeaseUntil, c.Lease = nil, nil, ""
	c.Membership.ContinuousChecking = false
	c.Membership.ContinuousAttempts = 0
	if p.ContinuousCheckEnabled {
		next := now.Add(continuousAdmissionInterval(*p))
		c.NextCheckAt = &next
	}
	return saveAdmissionCandidate(ctx, tx, c)
}

func applyAdmissionBindings(ctx context.Context, tx *sql.Tx, c *admissionCandidate, current, desired []admissionGroupBinding, mode string) error {
	m := &c.Membership
	m.Mode, m.Before, m.Added, m.Removed = mode, append([]admissionGroupBinding(nil), current...), nil, nil
	m.Target = nil
	m.After = nil
	for _, binding := range desired {
		if existing := findAdmissionBinding(current, binding.GroupID); existing != nil {
			m.After = append(m.After, *existing)
			continue
		}
		if err := insertAdmissionBinding(ctx, tx, c.AccountID, &binding); err != nil {
			return err
		}
		m.Added = append(m.Added, binding)
		m.After = append(m.After, binding)
	}
	for _, binding := range current {
		if findAdmissionBinding(desired, binding.GroupID) == nil {
			m.Removed = append(m.Removed, binding)
		}
	}
	if err := removeAdmissionOriginals(ctx, tx, c.AccountID, m.Removed); err != nil {
		return err
	}
	return admissionGroupChanged(ctx, tx, c.AccountID, mergeGroupIDs(admissionBindingIDs(current), admissionBindingIDs(desired)))
}

func insertAdmissionBinding(ctx context.Context, tx *sql.Tx, id int64, binding *admissionGroupBinding) error {
	err := tx.QueryRowContext(ctx, `INSERT INTO account_groups(account_id,group_id,priority,allowed_models,created_at)
		VALUES($1,$2,$3,$4::jsonb,$5) ON CONFLICT DO NOTHING RETURNING created_at`, id, binding.GroupID, binding.Priority,
		admissionNullableJSON(binding.AllowedModels), binding.CreatedAt).Scan(&binding.CreatedAt)
	if admissionNoRows(err) {
		return infraerrors.Conflict("QUALITY_ADMISSION_MEMBERSHIP", "分组被其他操作建立，请重试")
	}
	return err
}

func removeAdmissionOriginals(ctx context.Context, tx *sql.Tx, id int64, bindings []admissionGroupBinding) error {
	for _, binding := range bindings {
		result, err := tx.ExecContext(ctx, `DELETE FROM account_groups WHERE account_id=$1 AND group_id=$2 AND created_at=$3
			AND priority=$4 AND allowed_models IS NOT DISTINCT FROM $5::jsonb`, id, binding.GroupID, binding.CreatedAt, binding.Priority, admissionNullableJSON(binding.AllowedModels))
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return infraerrors.Conflict("QUALITY_ADMISSION_MEMBERSHIP", "分组被其他操作修改，请重试")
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

func clearAdmissionOwnership(m *admissionMembership) {
	m.Target, m.Added, m.Removed, m.Before, m.After = nil, nil, nil, nil, nil
}
