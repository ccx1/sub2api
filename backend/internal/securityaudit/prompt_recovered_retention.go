package securityaudit

import (
	"context"
	"errors"
)

func promptResultForRetention(snapshot PromptSnapshot, result *NormalizedResult) *NormalizedResult {
	if result == nil || !snapshot.NoBodyRetention {
		return result
	}
	copy := *result
	copy.ScannerEvidence = nil
	copy.UnknownCategories = nil
	return &copy
}

// 恢复正文只在有限内存任务内审核；完成后仅保存脱敏后的结论和元数据。
func (r *PostgreSQLRepository) RecordRecoveredAsync(ctx context.Context, snapshot PromptSnapshot, configVersion int64, result *NormalizedResult, storePassEvents bool) (*Event, error) {
	if r == nil || r.db == nil || result == nil || !snapshot.NoBodyRetention {
		return nil, errors.New("recovered audit requires private snapshot and result")
	}
	result = promptResultForRetention(snapshot, result)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	job, err := insertJob(ctx, tx, snapshot.Redacted(), ModeAsync, configVersion, "done", 1)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE prompt_audit_jobs SET attempts=1 WHERE id=$1", job.ID); err != nil {
		return nil, err
	}
	var event *Event
	if shouldStorePromptAuditEvent(result.Decision, storePassEvents) {
		event, err = insertEvent(ctx, tx, job.ID, snapshot.Redacted(), configVersion, result)
		if err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return event, nil
}
