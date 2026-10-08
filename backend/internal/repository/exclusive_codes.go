package repository

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *exclusiveHostingRepository) GenerateCodes(ctx context.Context, adminID int64, in service.ExclusiveGenerateInput) ([]service.ExclusiveCode, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	tiers, err := json.Marshal(in.Tiers)
	if err != nil {
		return nil, err
	}
	if in.Tiers == nil {
		tiers = []byte("[]")
	}
	result := []service.ExclusiveCode{}
	for i := 0; i < in.Count; i++ {
		code, err := service.GenerateRedeemCode()
		if err != nil {
			return nil, err
		}
		var id int64
		if err = tx.QueryRowContext(ctx, `INSERT INTO redeem_codes(code,type,value,status,notes,validity_days,expires_at,created_at) VALUES($1,'exclusive_account',0,'unused',$2,$3,$4,NOW()) RETURNING id`, code, in.Notes, in.ValidityDays, in.ExpiresAt).Scan(&id); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO exclusive_code_specs(redeem_code_id,platform,tiers,with_proxy,max_activations) VALUES($1,$2,$3::jsonb,$4,$5)`, id, in.Platform, string(tiers), in.WithProxy, in.MaxActivations); err != nil {
			return nil, err
		}
		item, err := exclusiveCodeBy(ctx, tx, "c.id", id, false)
		if err != nil {
			return nil, err
		}
		result = append(result, *item)
		if err = exclusiveAudit(ctx, tx, id, adminID, "generate", nil, in, "生成独享兑换码"); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}
func (r *exclusiveHostingRepository) AdjustCode(ctx context.Context, adminID, codeID int64, in service.ExclusiveCodeAdjustment) (*service.ExclusiveCode, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	code, err := exclusiveCodeBy(ctx, tx, "c.id", codeID, true)
	if err != nil {
		return nil, err
	}
	before := *code
	if code.ServiceExpiresAt != nil && !code.ServiceExpiresAt.After(time.Now()) || code.ServiceStartedAt == nil && code.ExpiresAt != nil && !code.ExpiresAt.After(time.Now()) {
		return nil, exclusiveError("EXCLUSIVE_CODE_EXPIRED", "已到期的独享码不可调整")
	}
	if err = applyExclusiveAdjustment(code, in); err != nil {
		return nil, err
	}
	if code.MaxActivations > 1 && code.ServiceStartedAt != nil && code.BoundUserID == nil && !in.ClearBinding && before.MaxActivations == 1 {
		var owner int64
		if err = tx.QueryRowContext(ctx, `SELECT owner_user_id FROM exclusive_grant_events WHERE redeem_code_id=$1 ORDER BY id LIMIT 1`, codeID).Scan(&owner); err != nil {
			return nil, err
		}
		code.BoundUserID = &owner
	}
	raw, err := json.Marshal(code.Tiers)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE exclusive_code_specs SET max_activations=$2,bound_user_id=$3,disabled=$4,tiers=$5::jsonb,with_proxy=$6,updated_at=NOW() WHERE redeem_code_id=$1`, codeID, code.MaxActivations, code.BoundUserID, code.Disabled, string(raw), code.WithProxy)
	if err != nil {
		return nil, err
	}
	code.Status = exclusiveCodeStatus(code, time.Now())
	code.RemainingActivations = code.MaxActivations - code.UsedActivations
	if _, err = tx.ExecContext(ctx, `UPDATE redeem_codes SET validity_days=$2,status=$3 WHERE id=$1`, codeID, code.ValidityDays, code.Status); err != nil {
		return nil, err
	}
	if err = exclusiveAudit(ctx, tx, codeID, adminID, "adjust", before, code, in.Reason); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return code, nil
}
func applyExclusiveAdjustment(code *service.ExclusiveCode, in service.ExclusiveCodeAdjustment) error {
	ops := 0
	if in.MaxActivations != nil {
		ops++
	}
	if in.Delta != nil {
		ops++
	}
	if in.VoidRemaining {
		ops++
	}
	if ops > 1 {
		return exclusiveError("EXCLUSIVE_INVALID", "次数修改方式只能选择一种")
	}
	if code.ServiceStartedAt != nil && (in.Tiers != nil || in.ValidityDays != nil || in.WithProxy != nil) {
		return exclusiveError("EXCLUSIVE_SPEC_LOCKED", "已启用的兑换码不能修改规格")
	}
	if in.MaxActivations != nil {
		code.MaxActivations = *in.MaxActivations
	}
	if in.Delta != nil {
		if *in.Delta < -1000 || *in.Delta > 1000 {
			return exclusiveError("EXCLUSIVE_INVALID", "调整次数超出范围")
		}
		code.MaxActivations += *in.Delta
	}
	if in.VoidRemaining {
		code.MaxActivations = code.UsedActivations
	}
	if code.MaxActivations < 0 || code.MaxActivations == 0 && !in.VoidRemaining || code.MaxActivations > 1000 || code.MaxActivations < code.UsedActivations {
		return exclusiveError("EXCLUSIVE_INVALID", "次数上限不能少于已用次数或超过1000")
	}
	if in.ClearBinding {
		code.BoundUserID = nil
	}
	if in.Disabled != nil {
		code.Disabled = *in.Disabled
	}
	if in.ValidityDays != nil {
		if *in.ValidityDays < 1 || *in.ValidityDays > 36500 {
			return exclusiveError("EXCLUSIVE_INVALID", "有效天数超出范围")
		}
		code.ValidityDays = *in.ValidityDays
	}
	if in.WithProxy != nil {
		code.WithProxy = *in.WithProxy
	}
	if in.Tiers != nil {
		normalized := []string{}
		for _, tier := range *in.Tiers {
			value, err := service.NormalizeSharedPoolTierOverride(code.Platform, service.AccountTypeOAuth, tier)
			if err != nil {
				return err
			}
			if value == "" {
				return exclusiveError("EXCLUSIVE_INVALID", "档位不可为空")
			}
			if !slices.Contains(normalized, value) {
				normalized = append(normalized, value)
			}
		}
		code.Tiers = normalized
	}
	return nil
}
