package repository

import (
	"context"
	"database/sql"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func withdrawAdmission(ctx context.Context, tx *sql.Tx, c *admissionCandidate, a *admissionAccount, status, reason string) error {
	current, err := admissionBindings(ctx, tx, c.AccountID)
	if err != nil {
		return err
	}
	if !admissionMembershipUnchanged(c, current) {
		admissionConflict(c, "入选后分组被人工修改，停止自动操作，请人工处理恢复")
		return saveAdmissionCandidate(ctx, tx, c)
	}
	m := &c.Membership
	added, restore := m.Added, m.Removed
	if !m.Captured && m.Target != nil {
		added = []admissionGroupBinding{*m.Target}
		if m.Mode == "replace" {
			restore = m.Original
		}
	}
	if m.Prechecked && status == "ineligible" {
		restore = m.Original
	}
	// 暂退候补/重检恢复进入优选前的待选关系；永久退出恢复真正原规则分组。
	desired := []admissionGroupBinding{}
	for _, binding := range current {
		if findAdmissionBinding(added, binding.GroupID) == nil {
			desired = append(desired, binding)
		}
	}
	desired = mergeAdmissionBindings(desired, restore)
	desired = preserveAdmissionPrivate(a, current, desired)
	if err = validateAdmissionRestore(ctx, tx, a, desired); err != nil {
		return err
	}
	for _, binding := range desired {
		if findAdmissionBinding(current, binding.GroupID) != nil {
			continue
		}
		if err = insertAdmissionBinding(ctx, tx, c.AccountID, &binding); err != nil {
			return err
		}
	}
	remove := []admissionGroupBinding{}
	for _, binding := range added {
		if findAdmissionBinding(desired, binding.GroupID) == nil {
			remove = append(remove, binding)
		}
	}
	if err = removeAdmissionOriginals(ctx, tx, c.AccountID, remove); err != nil {
		return err
	}
	if err = admissionGroupChanged(ctx, tx, c.AccountID, mergeGroupIDs(admissionBindingIDs(current), admissionBindingIDs(desired))); err != nil {
		return err
	}
	clearAdmissionOwnership(m)
	c.AdmittedAt = nil
	c.Status, c.Reason = status, reason
	return saveAdmissionCandidate(ctx, tx, c)
}

// withdrawContinuousAdmission removes only the membership owned by admission
// and restores the rule's source group. The original snapshot is retained so a
// later qualification can use the same precheck/fallback context.
func withdrawContinuousAdmission(ctx context.Context, tx *sql.Tx, c *admissionCandidate, a *admissionAccount, status, reason string) error {
	if c.Membership.Source == nil {
		admissionConflict(c, "缺少待选分组快照，无法自动降级")
		return saveAdmissionCandidate(ctx, tx, c)
	}
	current, err := admissionBindings(ctx, tx, c.AccountID)
	if err != nil {
		return err
	}
	if !admissionMembershipUnchanged(c, current) {
		admissionConflict(c, "入选后分组被人工修改，停止自动操作，请人工处理恢复")
		return saveAdmissionCandidate(ctx, tx, c)
	}
	m := c.Membership
	added := append([]admissionGroupBinding(nil), m.Added...)
	if len(added) == 0 && m.Target != nil {
		added = []admissionGroupBinding{*m.Target}
	}
	desired := make([]admissionGroupBinding, 0, len(current)+1)
	for _, binding := range current {
		if findAdmissionBinding(added, binding.GroupID) == nil {
			desired = append(desired, binding)
		}
	}
	if m.Source != nil && findAdmissionBinding(desired, m.Source.GroupID) == nil {
		desired = append(desired, *m.Source)
	}
	desired = preserveAdmissionPrivate(a, current, desired)
	if err = validateAdmissionRestore(ctx, tx, a, desired); err != nil {
		return err
	}
	for _, binding := range desired {
		if findAdmissionBinding(current, binding.GroupID) != nil {
			continue
		}
		if err = insertAdmissionBinding(ctx, tx, c.AccountID, &binding); err != nil {
			return err
		}
	}
	remove := make([]admissionGroupBinding, 0, len(added))
	for _, binding := range added {
		if findAdmissionBinding(desired, binding.GroupID) == nil && findAdmissionBinding(current, binding.GroupID) != nil {
			remove = append(remove, binding)
		}
	}
	if err = removeAdmissionOriginals(ctx, tx, c.AccountID, remove); err != nil {
		return err
	}
	if err = admissionGroupChanged(ctx, tx, c.AccountID, mergeGroupIDs(admissionBindingIDs(current), admissionBindingIDs(desired))); err != nil {
		return err
	}
	// Keep the captured source/original snapshot, but discard ownership of the
	// target bindings so the next admission can capture a fresh target lease.
	// Preserve the source binding as the next pending attempt's anchor.
	c.Membership.Target, c.Membership.Added, c.Membership.Removed = nil, nil, nil
	c.Membership.Before, c.Membership.After = nil, nil
	c.Membership.ContinuousChecking, c.Membership.ContinuousAttempts = false, 0
	c.Membership.RoutingPending = false
	c.AdmittedAt, c.QualifiedAt = nil, nil
	c.Status, c.Reason, c.Lease, c.LeaseUntil = status, reason, "", nil
	c.NextCheckAt = nil
	c.ConsecutivePasses, c.Attempts = 0, 0
	if status == "pending" && c.Membership.Source != nil {
		c.Membership.Captured = true
	}
	return nil
}

func validateAdmissionRestore(ctx context.Context, tx *sql.Tx, a *admissionAccount, bindings []admissionGroupBinding) error {
	for _, binding := range bindings {
		private, err := validateAdmissionPrivateBinding(ctx, tx, a, binding.GroupID)
		if err != nil {
			return err
		}
		if private {
			continue
		}
		p := service.QualityAdmissionPolicy{TargetGroupID: binding.GroupID}
		g, err := admissionTarget(ctx, tx, &p)
		if err != nil {
			if infraerrors.Code(err) == 400 {
				return infraerrors.BadRequest("QUALITY_ADMISSION_RESTORE_GROUP", "原分组已删除、停用或不兼容，无法恢复")
			}
			return err
		}
		valid, err := admissionGroupCompatible(ctx, tx, a, g)
		if err != nil {
			return err
		}
		if !valid {
			return infraerrors.BadRequest("QUALITY_ADMISSION_RESTORE_GROUP", "原分组不符合当前共享授权或套餐资格，无法恢复")
		}
	}
	return nil
}
