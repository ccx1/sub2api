package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *openAIExcelOAuthRepository) SaveExcelLoginConfig(ctx context.Context, id int64, enabled bool, ciphertext, revision string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = lockExcelAccount(ctx, tx, id); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO openai_excel_oauth_configs(account_id,enabled,login_ciphertext,revision) VALUES($1,$2,$3,$4)
ON CONFLICT(account_id) DO UPDATE SET enabled=EXCLUDED.enabled,login_ciphertext=EXCLUDED.login_ciphertext,revision=EXCLUDED.revision,updated_at=NOW()`, id, enabled, ciphertext, revision)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE openai_excel_oauth_tasks SET status='cancelled',stage='cancelled',updated_at=NOW() WHERE account_id=$1 AND status IN ('pending','running')`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *openAIExcelOAuthRepository) ReadExcelLoginConfig(ctx context.Context, id int64) (bool, string, error) {
	var enabled bool
	var ciphertext string
	err := r.db.QueryRowContext(ctx, `SELECT enabled,login_ciphertext FROM openai_excel_oauth_configs WHERE account_id=$1`, id).Scan(&enabled, &ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return false, "", nil
	}
	return enabled, ciphertext, err
}

// Worker 每次 claim 按真实当前账号生成任务；无需常驻新调度器。
// 账号行锁串行化两个 worker，租约过期和失败都有冷却，回调只认活动租约。
func (r *openAIExcelOAuthRepository) ClaimExcelTask(ctx context.Context, worker string) (*service.OpenAIExcelTask, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, `UPDATE openai_excel_oauth_tasks SET status='failed',stage='failed',error_code='lease_expired',updated_at=NOW() WHERE status='running' AND lease_until<NOW()`)
	if err != nil {
		return nil, err
	}
	var account service.Account
	var credentials []byte
	var cipher, configRevision, grantRevision string
	err = tx.QueryRowContext(ctx, `SELECT a.id,a.platform,a.type,a.credentials,c.login_ciphertext,c.revision,COALESCE(g.revision,'')
FROM accounts a JOIN openai_excel_oauth_configs c ON c.account_id=a.id AND c.enabled
LEFT JOIN openai_excel_oauth_credentials g ON g.account_id=a.id
WHERE a.deleted_at IS NULL AND a.platform='openai' AND a.type='oauth' AND a.status='active' AND a.schedulable
AND a.extra->'openai_excel_bps'='true'::jsonb AND COALESCE(a.credentials->>'client_id','')<>'app_fnr0pYvVwwFDocDumLG3H2Bp'
AND NOT EXISTS(SELECT 1 FROM settings WHERE key='excel_bps_enabled' AND value='false')
AND (g.account_id IS NULL OR a.extra->'openai_excel_bps_authorization_pending'='true'::jsonb)
AND NOT EXISTS(SELECT 1 FROM openai_excel_oauth_tasks t WHERE t.account_id=a.id AND (t.status IN ('pending','running') OR (t.status='failed' AND t.updated_at>NOW()-INTERVAL '15 minutes')))
ORDER BY c.updated_at,a.id LIMIT 1 FOR UPDATE OF a SKIP LOCKED`).Scan(&account.ID, &account.Platform, &account.Type, &credentials, &cipher, &configRevision, &grantRevision)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(credentials, &account.Credentials); err != nil {
		return nil, err
	}
	task := &service.OpenAIExcelTask{AccountID: account.ID, Status: "running", Stage: "starting", ExpectedRevision: grantRevision, Binding: service.OpenAIExcelAccountBinding(&account), ConfigRevision: configRevision, LoginCiphertext: cipher}
	err = tx.QueryRowContext(ctx, `INSERT INTO openai_excel_oauth_tasks(account_id,status,worker_id,stage,expected_revision,account_binding,config_revision,lease_until)
VALUES($1,'running',$2,'starting',$3,$4,$5,NOW()+INTERVAL '12 minutes') RETURNING id`, account.ID, worker, grantRevision, task.Binding, configRevision).Scan(&task.ID)
	if err != nil {
		return nil, err
	}
	return task, tx.Commit()
}

func (r *openAIExcelOAuthRepository) GetExcelTask(ctx context.Context, id int64, worker string) (*service.OpenAIExcelTask, error) {
	task := &service.OpenAIExcelTask{}
	err := r.db.QueryRowContext(ctx, `SELECT id,account_id,status,stage,error_code,expected_revision,account_binding,config_revision FROM openai_excel_oauth_tasks WHERE id=$1 AND worker_id=$2 AND status='running' AND lease_until>NOW()`, id, worker).Scan(&task.ID, &task.AccountID, &task.Status, &task.Stage, &task.ErrorCode, &task.ExpectedRevision, &task.Binding, &task.ConfigRevision)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return task, err
}

func (r *openAIExcelOAuthRepository) ProgressExcelTask(ctx context.Context, id int64, worker, stage string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE openai_excel_oauth_tasks SET stage=$3,updated_at=NOW() WHERE id=$1 AND worker_id=$2 AND status='running' AND lease_until>NOW()`, id, worker, stage)
	return err
}
func (r *openAIExcelOAuthRepository) FailExcelTask(ctx context.Context, id int64, worker, code string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE openai_excel_oauth_tasks SET status='failed',stage='failed',error_code=$3,updated_at=NOW() WHERE id=$1 AND worker_id=$2 AND status='running'`, id, worker, code)
	return err
}
func (r *openAIExcelOAuthRepository) LatestExcelTask(ctx context.Context, id int64) (*service.OpenAIExcelTask, error) {
	task := &service.OpenAIExcelTask{}
	err := r.db.QueryRowContext(ctx, `SELECT id,account_id,status,stage,error_code FROM openai_excel_oauth_tasks WHERE account_id=$1 ORDER BY id DESC LIMIT 1`, id).Scan(&task.ID, &task.AccountID, &task.Status, &task.Stage, &task.ErrorCode)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return task, err
}

func finishExcelGrantTask(ctx context.Context, tx *sql.Tx, m service.OpenAIExcelGrantMutation) (bool, error) {
	if m.TaskID == 0 {
		return true, nil
	}
	result, err := tx.ExecContext(ctx, `UPDATE openai_excel_oauth_tasks t SET status='succeeded',stage='succeeded',updated_at=NOW()
WHERE t.id=$1 AND t.account_id=$2 AND t.worker_id=$3 AND t.status='running' AND t.lease_until>NOW()
AND t.expected_revision=$4 AND t.account_binding=$5
AND EXISTS(SELECT 1 FROM openai_excel_oauth_configs c WHERE c.account_id=t.account_id AND c.enabled AND c.revision=t.config_revision)
AND EXISTS(SELECT 1 FROM accounts a WHERE a.id=t.account_id AND a.deleted_at IS NULL AND a.status='active' AND a.schedulable AND a.extra->'openai_excel_bps'='true'::jsonb)`, m.TaskID, m.AccountID, m.WorkerID, m.ExpectedRevision, m.Binding)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
