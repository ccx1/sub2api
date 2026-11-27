package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func readUsageBillingSettlementReceipt(ctx context.Context, tx *sql.Tx, cmd *service.UsageBillingCommand) (json.RawMessage, error) {
	var fingerprint string
	var receipt []byte
	err := tx.QueryRowContext(ctx, `
		SELECT request_fingerprint, receipt FROM usage_billing_settlement_receipts
		WHERE request_id = $1 AND api_key_id = $2
	`, cmd.RequestID, cmd.APIKeyID).Scan(&fingerprint, &receipt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if fingerprint != cmd.RequestFingerprint {
		return nil, service.ErrUsageBillingRequestConflict
	}
	if !json.Valid(receipt) {
		return nil, errors.New("stored settlement receipt is invalid")
	}
	return append(json.RawMessage(nil), receipt...), nil
}

func writeUsageBillingSettlementReceipt(ctx context.Context, tx *sql.Tx, cmd *service.UsageBillingCommand) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO usage_billing_settlement_receipts (request_id, api_key_id, request_fingerprint, receipt)
		VALUES ($1, $2, $3, $4::jsonb)
	`, cmd.RequestID, cmd.APIKeyID, cmd.RequestFingerprint, string(cmd.SettlementReceipt))
	return err
}

func (r *usageBillingRepository) GetSettlementReceipt(ctx context.Context, requestID string, apiKeyID int64) (json.RawMessage, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("settlement receipt repository unavailable")
	}
	var receipt []byte
	err := r.db.QueryRowContext(ctx, `SELECT receipt FROM usage_billing_settlement_receipts
		WHERE request_id=$1 AND api_key_id=$2`, requestID, apiKeyID).Scan(&receipt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return append(json.RawMessage(nil), receipt...), nil
}
