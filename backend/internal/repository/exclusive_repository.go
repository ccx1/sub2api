package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

type exclusiveHostingRepository struct{ db *sql.DB }

func NewExclusiveHostingRepository(db *sql.DB) service.ExclusiveHostingRepository {
	return &exclusiveHostingRepository{db: db}
}
func exclusiveError(reason, message string) error { return infraerrors.BadRequest(reason, message) }
func (r *exclusiveHostingRepository) Settings(ctx context.Context) (*service.ExclusiveHostingSettings, error) {
	return exclusiveSettings(ctx, r.db)
}
func exclusiveSettings(ctx context.Context, exec sqlExecutor) (*service.ExclusiveHostingSettings, error) {
	rows, err := exec.QueryContext(ctx, `SELECT config FROM exclusive_hosting_settings WHERE id=1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, sql.ErrNoRows
	}
	var raw []byte
	if err = rows.Scan(&raw); err != nil {
		return nil, err
	}
	in := &service.ExclusiveHostingSettings{}
	if err = json.Unmarshal(raw, in); err != nil {
		return nil, err
	}
	if in.QualityRuleIDs == nil {
		in.QualityRuleIDs = map[string]map[string]int64{}
	}
	return in, rows.Err()
}
func (r *exclusiveHostingRepository) SaveSettings(ctx context.Context, in service.ExclusiveHostingSettings) error {
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `UPDATE exclusive_hosting_settings SET config=$1::jsonb,updated_at=NOW() WHERE id=1`, string(raw))
	return err
}

const exclusiveCodeColumns = `c.id,c.code,s.platform,s.tiers,s.max_activations,s.used_activations,c.validity_days,s.with_proxy,s.disabled,s.bound_user_id,c.expires_at,s.service_started_at,s.service_expires_at,c.created_at,COALESCE(c.notes,'')`

type exclusiveScanner interface{ Scan(...any) error }

func scanExclusiveCode(row exclusiveScanner) (*service.ExclusiveCode, error) {
	v := &service.ExclusiveCode{}
	var raw []byte
	err := row.Scan(&v.ID, &v.Code, &v.Platform, &raw, &v.MaxActivations, &v.UsedActivations, &v.ValidityDays, &v.WithProxy, &v.Disabled, &v.BoundUserID, &v.ExpiresAt, &v.ServiceStartedAt, &v.ServiceExpiresAt, &v.CreatedAt, &v.Notes)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &v.Tiers); err != nil {
		return nil, err
	}
	if v.Tiers == nil {
		v.Tiers = []string{}
	}
	v.RemainingActivations = v.MaxActivations - v.UsedActivations
	v.Status = exclusiveCodeStatus(v, time.Now())
	return v, nil
}
func exclusiveCodeStatus(v *service.ExclusiveCode, now time.Time) string {
	if v.Disabled {
		return "disabled"
	}
	if v.ServiceExpiresAt != nil && !v.ServiceExpiresAt.After(now) || v.ServiceStartedAt == nil && v.ExpiresAt != nil && !v.ExpiresAt.After(now) {
		return "expired"
	}
	if v.UsedActivations >= v.MaxActivations {
		return "used"
	}
	if v.ServiceStartedAt != nil {
		return "active"
	}
	return "unused"
}
func exclusiveCodeBy(ctx context.Context, tx *sql.Tx, by string, value any, lock bool) (*service.ExclusiveCode, error) {
	query := `SELECT ` + exclusiveCodeColumns + ` FROM redeem_codes c JOIN exclusive_code_specs s ON s.redeem_code_id=c.id WHERE ` + by + `=$1 AND c.type='exclusive_account'`
	if lock {
		query += ` FOR UPDATE OF c,s`
	}
	v, err := scanExclusiveCode(tx.QueryRowContext(ctx, query, value))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, exclusiveError("EXCLUSIVE_CODE_NOT_FOUND", "独享兑换码不存在")
	}
	return v, err
}
func exclusivePage(page, size int) (int, int) {
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	return page, size
}
func (r *exclusiveHostingRepository) PreviewCode(ctx context.Context, userID int64, code string) (*service.ExclusiveCode, error) {
	v, err := scanExclusiveCode(r.db.QueryRowContext(ctx, `SELECT `+exclusiveCodeColumns+` FROM redeem_codes c JOIN exclusive_code_specs s ON s.redeem_code_id=c.id WHERE c.code=$1 AND c.type='exclusive_account'`, code))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, exclusiveError("EXCLUSIVE_CODE_NOT_FOUND", "独享兑换码不存在")
	}
	if err != nil {
		return nil, err
	}
	if v.BoundUserID != nil && *v.BoundUserID != userID {
		return nil, exclusiveError("EXCLUSIVE_CODE_BOUND", "兑换码已绑定其他用户")
	}
	// 普通用户只需要规格和剩余次数；管理员备注属于后台信息。
	v.Notes = ""
	return v, nil
}
func (r *exclusiveHostingRepository) ListCodes(ctx context.Context, in service.ExclusiveCodeFilter) (*service.ExclusiveCodePage, error) {
	page, size := exclusivePage(in.Page, in.PageSize)
	where := ` WHERE c.type='exclusive_account' AND ($1='' OR c.code ILIKE '%'||$1||'%' OR c.notes ILIKE '%'||$1||'%') AND ($2='' OR (CASE WHEN s.disabled THEN 'disabled' WHEN COALESCE(s.service_expires_at,CASE WHEN s.service_started_at IS NULL THEN c.expires_at END)<=NOW() THEN 'expired' WHEN s.used_activations>=s.max_activations THEN 'used' WHEN s.service_started_at IS NOT NULL THEN 'active' ELSE 'unused' END)=$2)`
	result := &service.ExclusiveCodePage{Items: []service.ExclusiveCode{}, Page: page, PageSize: size}
	where += ` AND ($3='' OR s.platform=$3) AND (NOT $4 OR s.max_activations>s.used_activations)`
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM redeem_codes c JOIN exclusive_code_specs s ON s.redeem_code_id=c.id`+where, in.Search, in.Status, in.Platform, in.RemainingOnly).Scan(&result.Total); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+exclusiveCodeColumns+` FROM redeem_codes c JOIN exclusive_code_specs s ON s.redeem_code_id=c.id`+where+` ORDER BY c.id DESC LIMIT $5 OFFSET $6`, in.Search, in.Status, in.Platform, in.RemainingOnly, size, (page-1)*size)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		item, err := scanExclusiveCode(rows)
		if err != nil {
			return nil, err
		}
		result.Items = append(result.Items, *item)
	}
	return result, rows.Err()
}
func exclusiveAudit(ctx context.Context, tx *sql.Tx, id, actor int64, operation string, before, after any, reason string) error {
	b, err := json.Marshal(before)
	if err != nil {
		return err
	}
	a, err := json.Marshal(after)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO exclusive_code_adjustments(redeem_code_id,actor_user_id,operation,before_value,after_value,reason) VALUES($1,$2,$3,$4::jsonb,$5::jsonb,$6)`, id, actor, operation, string(b), string(a), reason)
	return err
}
