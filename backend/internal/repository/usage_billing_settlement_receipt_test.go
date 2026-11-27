//go:build unit

package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func settlementTestCommand() *service.UsageBillingCommand {
	return &service.UsageBillingCommand{RequestID: "receipt-1", APIKeyID: 2, UserID: 3, AccountID: 4,
		SettlementReceipt: json.RawMessage(`{"version":1,"image":{"actual_cost":0.25,"image_count":1}}`)}
}

func expectSettlementClaim(mock sqlmock.Sqlmock, cmd *service.UsageBillingCommand) {
	mock.ExpectBegin()
	mock.ExpectQuery("INSERT INTO usage_billing_dedup").WithArgs(cmd.RequestID, cmd.APIKeyID, sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	mock.ExpectQuery("SELECT request_fingerprint.*usage_billing_dedup_archive").
		WithArgs(cmd.RequestID, cmd.APIKeyID).WillReturnError(sql.ErrNoRows)
}

func TestSettlementReceiptCommitsWithChargeAndReplaysCanonical(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	cmd := settlementTestCommand()
	cmd.BalanceCost = 0.25
	expectSettlementClaim(mock, cmd)
	mock.ExpectQuery("SELECT request_fingerprint, receipt FROM usage_billing_settlement_receipts").
		WithArgs(cmd.RequestID, cmd.APIKeyID).WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery(conditionalBalanceDeductSQL).WithArgs(0.25, cmd.UserID).
		WillReturnRows(sqlmock.NewRows([]string{"balance"}).AddRow(99.75))
	mock.ExpectExec("INSERT INTO usage_billing_settlement_receipts").
		WithArgs(cmd.RequestID, cmd.APIKeyID, sqlmock.AnyArg(), string(cmd.SettlementReceipt)).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	repo := NewUsageBillingRepository(nil, db)
	first, err := repo.Apply(context.Background(), cmd)
	require.NoError(t, err)
	require.True(t, first.Applied)
	require.JSONEq(t, string(cmd.SettlementReceipt), string(first.SettlementReceipt))
	canonical := string(first.SettlementReceipt)
	cmd.SettlementReceipt = json.RawMessage(`{"version":1,"image":{"actual_cost":999,"image_count":1}}`)
	mock.ExpectBegin()
	mock.ExpectQuery("INSERT INTO usage_billing_dedup").WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("SELECT request_fingerprint.*usage_billing_dedup").
		WillReturnRows(sqlmock.NewRows([]string{"fingerprint"}).AddRow(cmd.RequestFingerprint))
	mock.ExpectQuery("SELECT request_fingerprint, receipt FROM usage_billing_settlement_receipts").
		WillReturnRows(sqlmock.NewRows([]string{"fingerprint", "receipt"}).AddRow(cmd.RequestFingerprint, canonical))
	mock.ExpectRollback()
	duplicate, err := repo.Apply(context.Background(), cmd)
	require.NoError(t, err)
	require.False(t, duplicate.Applied)
	require.JSONEq(t, canonical, string(duplicate.SettlementReceipt))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestSettlementReceiptWriteFailureRollsBackCharge(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	cmd := settlementTestCommand()
	cmd.BalanceCost = 0.25
	expectSettlementClaim(mock, cmd)
	mock.ExpectQuery("SELECT request_fingerprint, receipt FROM usage_billing_settlement_receipts").WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery(conditionalBalanceDeductSQL).WillReturnRows(sqlmock.NewRows([]string{"balance"}).AddRow(99.75))
	mock.ExpectExec("INSERT INTO usage_billing_settlement_receipts").WillReturnError(errors.New("receipt write failed"))
	mock.ExpectRollback()
	result, err := NewUsageBillingRepository(nil, db).Apply(context.Background(), cmd)
	require.ErrorContains(t, err, "receipt write failed")
	require.Nil(t, result)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestSettlementReceiptLegacyDuplicateCannotInventReceipt(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	cmd := settlementTestCommand()
	cmd.Normalize()
	mock.ExpectBegin()
	mock.ExpectQuery("INSERT INTO usage_billing_dedup").WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("SELECT request_fingerprint.*usage_billing_dedup").
		WillReturnRows(sqlmock.NewRows([]string{"fingerprint"}).AddRow(cmd.RequestFingerprint))
	mock.ExpectQuery("SELECT request_fingerprint, receipt FROM usage_billing_settlement_receipts").WillReturnError(sql.ErrNoRows)
	mock.ExpectRollback()
	result, err := NewUsageBillingRepository(nil, db).Apply(context.Background(), cmd)
	require.ErrorContains(t, err, "existing charge has no settlement receipt")
	require.Nil(t, result)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestSettlementReceiptRejectsInvalidJSONAndBatchBeforeTransaction(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	cmd := settlementTestCommand()
	cmd.SettlementReceipt = json.RawMessage(`{"incomplete":`)
	_, err = NewUsageBillingRepository(nil, db).Apply(context.Background(), cmd)
	require.ErrorContains(t, err, "invalid settlement receipt")
	_, err = validateUsageBillingBatch([]*service.UsageBillingCommand{cmd})
	require.ErrorIs(t, err, errUsageBillingBatchReceipt)
	require.NoError(t, mock.ExpectationsWereMet())
}
