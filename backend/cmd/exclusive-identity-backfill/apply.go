package main

import (
	"context"
	"database/sql"
	"errors"

	"github.com/lib/pq"
)

const lockSQL = `LOCK TABLE accounts,shared_pool_accounts IN SHARE ROW EXCLUSIVE MODE`
const updateSQL = `UPDATE shared_pool_accounts SET upstream_identity=$2,upstream_identity_source='automatic',
 identity_released=FALSE,updated_at=NOW() WHERE account_id=$1 AND owner_user_id=$3
 AND COALESCE(upstream_identity,'')='' AND COALESCE(upstream_identity_source,'')<>'admin' AND NOT identity_released`

func executeBackfill(ctx context.Context, db *sql.DB, apply bool) (*backfillReport, error) {
	accounts, err := scanAccounts(ctx, db)
	if err != nil {
		return nil, errors.New("identity preview failed; verify database connectivity and migrations")
	}
	report := &backfillReport{Mode: "preview", Scanned: len(accounts), Accounts: classifyAccounts(accounts)}
	if !apply {
		return report, nil
	}
	return applyBackfill(ctx, db, accounts, report.Accounts)
}

func applyBackfill(ctx context.Context, db *sql.DB, original []accountRecord, preview []accountResult) (*backfillReport, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.New("identity apply transaction failed")
	}
	defer tx.Rollback()
	// 全表写锁防止其他未登记身份的账号在复核后改成同一身份；只在显式 apply 时持有。
	if _, err = tx.ExecContext(ctx, lockSQL); err != nil {
		return nil, errors.New("identity apply lock failed; no changes committed")
	}
	current, err := scanAccounts(ctx, tx)
	if err != nil {
		return nil, errors.New("identity apply rescan failed; no changes committed")
	}
	eligible := map[int64]accountRecord{}
	for i, item := range preview {
		if item.Status == "eligible" {
			eligible[item.AccountID] = original[i]
		}
	}
	report := &backfillReport{Mode: "apply", Scanned: len(current), Accounts: classifyAccounts(current)}
	for i, a := range current {
		if report.Accounts[i].Status != "eligible" {
			continue
		}
		if previous, ok := eligible[a.id]; !ok || previous != a {
			report.Accounts[i].Status = "skipped_changed"
			continue
		}
		status, err := applyIdentity(ctx, tx, a)
		if err != nil {
			return nil, errors.New("identity apply failed; no changes committed")
		}
		report.Accounts[i].Status = status
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.New("identity apply commit failed; rerun preview to verify database state")
	}
	return report, nil
}

func applyIdentity(ctx context.Context, tx *sql.Tx, a accountRecord) (string, error) {
	if _, err := tx.ExecContext(ctx, "SAVEPOINT identity_backfill_item"); err != nil {
		return "", err
	}
	result, err := tx.ExecContext(ctx, updateSQL, a.id, a.parsed, a.owner.Int64)
	status := "applied"
	if err != nil {
		var pg *pq.Error
		if !errors.As(err, &pg) || pg.Code != "23505" {
			return "", err
		}
		if _, err = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT identity_backfill_item"); err != nil {
			return "", err
		}
		status = "skipped_unique_conflict"
	} else if affected, countErr := result.RowsAffected(); countErr != nil {
		return "", countErr
	} else if affected != 1 {
		status = "skipped_changed"
	}
	_, err = tx.ExecContext(ctx, "RELEASE SAVEPOINT identity_backfill_item")
	return status, err
}
