package repository

import (
	"context"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 调用者须先锁账号；支持 Ent 事务 Client 和原生 SQL 事务。
func ValidateExclusiveIdentityUpdate(ctx context.Context, exec sqlExecutor, accountID int64, credentials map[string]any) error {
	rows, err := exec.QueryContext(ctx, `SELECT a.platform,COALESCE(s.upstream_identity,''),COALESCE(s.upstream_identity_source,''),EXISTS(SELECT 1 FROM exclusive_account_grants g WHERE g.account_id=a.id),a.type FROM accounts a JOIN shared_pool_accounts s ON s.account_id=a.id WHERE a.id=$1`, accountID)
	if err != nil {
		return err
	}
	if !rows.Next() {
		err = rows.Err()
		rows.Close()
		return err
	}
	var platform, old, source, kind string
	var hasGrant bool
	err = rows.Scan(&platform, &old, &source, &hasGrant, &kind)
	rows.Close()
	if err != nil {
		return err
	}
	identity := service.ExclusiveUpstreamIdentity(platform, credentials, kind)
	if old != "" && (hasGrant || source == "admin") && identity != "" && old != identity {
		return exclusiveError("EXCLUSIVE_IDENTITY_MISMATCH", "凭据必须属于原上游账号")
	}
	if identity == "" {
		if hasGrant && source != "admin" {
			return exclusiveError("EXCLUSIVE_IDENTITY_REQUIRED", "新凭据无法核验原上游身份")
		}
		return nil
	}
	if source == "admin" {
		return nil
	}
	_, err = exec.ExecContext(ctx, `UPDATE shared_pool_accounts SET upstream_identity=$2,upstream_identity_source='automatic',identity_released=FALSE WHERE account_id=$1`, accountID, identity)
	return exclusiveTranslateError(err)
}
func (r *exclusiveHostingRepository) SetIdentity(ctx context.Context, adminID, accountID int64, in service.ExclusiveIdentityInput) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockAdmissionRules(ctx, tx); err != nil {
		return err
	}
	if err = lockSharedAccount(ctx, tx, 0, accountID); err != nil {
		return err
	}
	var platform, old, kind string
	var active bool
	err = tx.QueryRowContext(ctx, `SELECT a.platform,COALESCE(s.upstream_identity,''),EXISTS(SELECT 1 FROM exclusive_account_grants g WHERE g.account_id=a.id AND g.revoked_at IS NULL AND g.expires_at>NOW()),a.type FROM accounts a JOIN shared_pool_accounts s ON s.account_id=a.id WHERE a.id=$1`, accountID).Scan(&platform, &old, &active, &kind)
	if err != nil {
		return err
	}
	if active {
		return exclusiveError("EXCLUSIVE_IDENTITY_LOCKED", "有效独享期间不能修改上游身份")
	}
	fields := map[string]any{}
	for k, v := range in.Fields {
		fields[k] = strings.TrimSpace(v)
	}
	identity := service.ExclusiveUpstreamIdentity(platform, fields, kind)
	if identity == "" {
		return exclusiveError("EXCLUSIVE_IDENTITY_REQUIRED", "缺少该平台支持的上游身份字段")
	}
	_, err = tx.ExecContext(ctx, `UPDATE shared_pool_accounts SET upstream_identity=$2,upstream_identity_source='admin',identity_released=FALSE,updated_at=NOW() WHERE account_id=$1`, accountID, identity)
	if err != nil {
		return exclusiveTranslateError(err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO shared_pool_identity_audits(account_id,actor_user_id,old_identity,new_identity,reason) VALUES($1,$2,NULLIF($3,''),$4,$5)`, accountID, adminID, old, identity, in.Reason)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// 新建归属事务使用此方法登记稳定身份，软删除记录可保留身份但不占唯一位置。
func RegisterExclusiveUpstreamIdentity(ctx context.Context, exec sqlExecutor, a *service.Account) error {
	identity := service.ExclusiveUpstreamIdentity(a.Platform, a.Credentials, a.Type)
	if identity == "" {
		return nil
	}
	_, err := exec.ExecContext(ctx, `UPDATE shared_pool_accounts SET upstream_identity=$2,upstream_identity_source='automatic' WHERE account_id=$1`, a.ID, identity)
	return exclusiveTranslateError(err)
}
