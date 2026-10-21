package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type openAIExcelOAuthRepository struct{ db *sql.DB }

func NewOpenAIExcelOAuthRepository(db *sql.DB) service.OpenAIExcelOAuthRepository {
	return &openAIExcelOAuthRepository{db: db}
}

func (r *openAIExcelOAuthRepository) GetExcelGrant(ctx context.Context, id int64) (*service.OpenAIExcelGrantRecord, error) {
	var record service.OpenAIExcelGrantRecord
	err := r.db.QueryRowContext(ctx, `SELECT credentials_ciphertext, revision, account_binding FROM openai_excel_oauth_credentials WHERE account_id=$1`, id).Scan(&record.Ciphertext, &record.Revision, &record.AccountBinding)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &record, err
}

func lockExcelAccount(ctx context.Context, tx *sql.Tx, id int64) (*service.Account, error) {
	account := &service.Account{ID: id}
	var credentials []byte
	err := tx.QueryRowContext(ctx, `SELECT platform,type,credentials FROM accounts WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&account.Platform, &account.Type, &credentials)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(credentials, &account.Credentials); err != nil {
		return nil, err
	}
	return account, nil
}

func (r *openAIExcelOAuthRepository) MutateExcelGrant(ctx context.Context, mutation service.OpenAIExcelGrantMutation) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	account, err := lockExcelAccount(ctx, tx, mutation.AccountID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if service.OpenAIExcelAccountBinding(account) != mutation.Binding {
		return false, nil
	}
	active, err := finishExcelGrantTask(ctx, tx, mutation)
	if err != nil || !active {
		return active, err
	}
	changed, err := writeExcelGrant(ctx, tx, mutation)
	if err != nil || !changed {
		return changed, err
	}
	if err := writeExcelGrantState(ctx, tx, mutation); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func writeExcelGrant(ctx context.Context, tx *sql.Tx, m service.OpenAIExcelGrantMutation) (bool, error) {
	var result sql.Result
	var err error
	switch {
	case m.Record == nil:
		result, err = tx.ExecContext(ctx, `DELETE FROM openai_excel_oauth_credentials WHERE account_id=$1 AND revision=$2`, m.AccountID, m.ExpectedRevision)
	case m.ExpectedRevision == "":
		result, err = tx.ExecContext(ctx, `INSERT INTO openai_excel_oauth_credentials(account_id,credentials_ciphertext,revision,account_binding) VALUES($1,$2,$3,$4) ON CONFLICT (account_id) DO NOTHING`, m.AccountID, m.Record.Ciphertext, m.Record.Revision, m.Record.AccountBinding)
	default:
		result, err = tx.ExecContext(ctx, `UPDATE openai_excel_oauth_credentials SET credentials_ciphertext=$3,revision=$4,account_binding=$5,updated_at=NOW() WHERE account_id=$1 AND revision=$2`, m.AccountID, m.ExpectedRevision, m.Record.Ciphertext, m.Record.Revision, m.Record.AccountBinding)
	}
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}

func writeExcelGrantState(ctx context.Context, tx *sql.Tx, m service.OpenAIExcelGrantMutation) error {
	raw, err := json.Marshal(m.State)
	if err != nil {
		return err
	}
	// 不恢复人工 status/schedulable、不改主凭据，只清理待授权标记。
	_, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=jsonb_set(CASE WHEN $3 THEN COALESCE(extra,'{}'::jsonb)-'openai_excel_bps_authorization_pending' ELSE COALESCE(extra,'{}'::jsonb) END,ARRAY['openai_excel_bps_credential_state'],$2::jsonb,true),updated_at=NOW() WHERE id=$1`, m.AccountID, string(raw), m.Ready)
	if err != nil {
		return err
	}
	if m.Record == nil && m.ExpectedRevision != "" {
		if _, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=jsonb_set(COALESCE(extra,'{}'::jsonb),ARRAY['openai_excel_bps_authorization_pending'],'true'::jsonb,true) WHERE id=$1 AND extra->'openai_excel_bps'='true'::jsonb`, m.AccountID); err != nil {
			return err
		}
	}
	return enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &m.AccountID, nil, nil)
}

func (r *openAIExcelOAuthRepository) RejectPrimaryExcelAccessToken(ctx context.Context, id int64, used string) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	account, err := lockExcelAccount(ctx, tx, id)
	if err != nil {
		return false, err
	}
	if !account.IsExcelOAuth() || account.GetCredential("access_token") != used || account.GetCredential("refresh_token") == "" {
		return false, nil
	}
	account.Credentials["expires_at"] = time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	raw, err := json.Marshal(account.Credentials)
	if err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE accounts SET credentials=$2::jsonb,updated_at=NOW() WHERE id=$1`, id, string(raw)); err != nil {
		return false, err
	}
	if err = writeExcelGrantState(ctx, tx, service.OpenAIExcelGrantMutation{AccountID: id, State: service.ExcelBPSGrantFailure("")}); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
