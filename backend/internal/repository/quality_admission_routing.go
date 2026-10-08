package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func prepareAdmissionCandidate(ctx context.Context, tx *sql.Tx, c *admissionCandidate, a *admissionAccount, p *service.QualityAdmissionPolicy) (bool, error) {
	bindings, err := admissionBindings(ctx, tx, c.AccountID)
	if err != nil {
		return false, err
	}
	source := findAdmissionBinding(bindings, p.SourceGroupID)
	if source == nil {
		admissionConflict(c, "账号已离开本规则待选组，停止自动分流")
		return false, nil
	}
	if c.Membership.Captured {
		if c.Membership.Source != nil && c.Membership.Source.GroupID == p.SourceGroupID && !admissionBindingEqual(*c.Membership.Source, *source) {
			admissionConflict(c, "待选分组关系被人工修改，停止自动分流")
			return false, nil
		}
		c.Membership.Source = source
		return true, nil
	}
	c.Membership.Captured, c.Membership.Source = true, source
	c.Membership.Original = append([]admissionGroupBinding(nil), bindings...)
	if marker, exists := a.Extra[service.QualityAdmissionPrecheckExtraKey]; exists {
		raw, err := json.Marshal(marker)
		if err != nil {
			return false, err
		}
		var precheck service.QualityAdmissionPrecheck
		if err = json.Unmarshal(raw, &precheck); err != nil {
			return false, err
		}
		if precheck.RuleID != p.ID || precheck.Generation != p.Generation {
			admissionConflict(c, "前置质检快照所属规则或版本不匹配，保留待选组")
			return false, nil
		}
		c.Membership.Prechecked = true
		c.Membership.Original = admissionBindingsForIDs(bindings, precheck.OriginalGroupIDs, a.Priority, p.SourceGroupID)
	}
	return true, nil
}

func admissionBindingsForIDs(current []admissionGroupBinding, ids []int64, priority int, exclude int64) []admissionGroupBinding {
	result := []admissionGroupBinding{}
	for _, id := range ids {
		if id <= 0 || id == exclude || findAdmissionBinding(result, id) != nil {
			continue
		}
		binding := findAdmissionBinding(current, id)
		if binding == nil {
			binding = &admissionGroupBinding{GroupID: id, Priority: priority, CreatedAt: time.Now().UTC().Truncate(time.Microsecond)}
		}
		result = append(result, *binding)
	}
	return result
}

func findAdmissionBinding(bindings []admissionGroupBinding, id int64) *admissionGroupBinding {
	for i := range bindings {
		if bindings[i].GroupID == id {
			copy := bindings[i]
			return &copy
		}
	}
	return nil
}

func admissionWithoutSource(bindings []admissionGroupBinding, source int64) []admissionGroupBinding {
	out := []admissionGroupBinding{}
	for _, binding := range bindings {
		if binding.GroupID != source {
			out = append(out, binding)
		}
	}
	return out
}

func routeAdmissionFailure(ctx context.Context, tx *sql.Tx, c *admissionCandidate, a *admissionAccount, p *service.QualityAdmissionPolicy) error {
	current, err := admissionBindings(ctx, tx, c.AccountID)
	if err != nil {
		return err
	}
	desired := admissionWithoutSource(c.Membership.Original, p.SourceGroupID)
	if !c.Membership.Prechecked && !a.Shared {
		desired = admissionWithoutSource(current, p.SourceGroupID)
	}
	if p.FailureMode == "group" {
		desired = admissionBindingsForIDs(current, []int64{p.FailureGroupID}, a.Priority, p.SourceGroupID)
	} else if a.Shared && !c.Membership.Prechecked && !service.ExclusiveAccountSelected(a.Account) {
		ids, err := admissionSharedOriginalGroups(ctx, tx, a, p)
		if err != nil {
			return err
		}
		desired = admissionBindingsForIDs(current, ids, a.Priority, p.SourceGroupID)
	}
	if len(desired) == 0 {
		admissionRoutingConflict(c, p, "未找到可用的原规则分组，修正去向后自动重试")
		return saveAdmissionCandidate(ctx, tx, c)
	}
	if p.MembershipMode == "append" {
		desired = mergeAdmissionBindings(admissionWithoutSource(current, p.SourceGroupID), desired)
	}
	desired = preserveAdmissionPrivate(a, current, desired)
	failurePolicy := *p
	failurePolicy.ModelID = ""
	if err = validateAdmissionDestinations(ctx, tx, a, &failurePolicy, desired); err != nil {
		if infraerrors.Code(err) != 400 {
			return err
		}
		admissionRoutingConflict(c, p, "未通过分流目标不兼容，修正后自动重试："+infraerrors.Message(err))
		return saveAdmissionCandidate(ctx, tx, c)
	}
	if err = applyAdmissionBindings(ctx, tx, c, current, desired, p.MembershipMode); err != nil {
		return err
	}
	c.Status, c.NextCheckAt, c.Lease, c.LeaseUntil = "failed", nil, "", nil
	c.Membership.RoutingPending = false
	c.Reason += "；已按未通过规则分流"
	// 原规则恢复是终态交付，不再拥有正常分组；不自动回收该账号。
	if p.FailureMode == "original" {
		clearAdmissionOwnership(&c.Membership)
	}
	return saveAdmissionCandidate(ctx, tx, c)
}

func admissionRoutingConflict(c *admissionCandidate, p *service.QualityAdmissionPolicy, reason string) {
	admissionConflict(c, reason)
	c.Membership.RoutingPending = true
	next := time.Now().Add(time.Duration(p.IntervalSeconds) * time.Second)
	c.NextCheckAt = &next
}

func mergeAdmissionBindings(first, second []admissionGroupBinding) []admissionGroupBinding {
	out := append([]admissionGroupBinding(nil), first...)
	for _, binding := range second {
		if findAdmissionBinding(out, binding.GroupID) == nil {
			out = append(out, binding)
		}
	}
	return out
}

func validateAdmissionDestinations(ctx context.Context, tx *sql.Tx, a *admissionAccount, p *service.QualityAdmissionPolicy, bindings []admissionGroupBinding) error {
	if a.Shared && len(bindings) > 50 {
		return infraerrors.BadRequest("QUALITY_ADMISSION_GROUP", "共享账号最多关联50个分组")
	}
	for _, binding := range bindings {
		private, err := validateAdmissionPrivateBinding(ctx, tx, a, binding.GroupID)
		if err != nil {
			return err
		}
		if private {
			continue
		}
		copy := *p
		copy.TargetGroupID = binding.GroupID
		if binding.GroupID != p.TargetGroupID {
			copy.ModelID = ""
		}
		g, err := admissionTarget(ctx, tx, &copy)
		if err != nil {
			return err
		}
		valid, err := admissionGroupCompatible(ctx, tx, a, g)
		if err != nil {
			return err
		}
		if !valid {
			return infraerrors.BadRequest("QUALITY_ADMISSION_GROUP", "分组不符合账号共享授权、套餐或隐私限制")
		}
	}
	return nil
}
