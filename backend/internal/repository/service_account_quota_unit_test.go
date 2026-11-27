//go:build unit

package repository

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestApplyUsageBillingEffectsServiceAccountQuota(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectBegin()
	tx, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	mock.ExpectQuery(accountQuotaIncrementSQL).WithArgs(2.5, int64(9)).
		WillReturnRows(sqlmock.NewRows(accountQuotaStateColumns).AddRow(12.5, 100, 0, 0, 0, 0))
	mock.ExpectCommit()
	result := &service.UsageBillingApplyResult{Applied: true}
	err = (&usageBillingRepository{}).applyUsageBillingEffects(t.Context(), tx,
		&service.UsageBillingCommand{AccountID: 9, AccountType: service.AccountTypeServiceAccount, AccountQuotaCost: 2.5}, result)
	require.NoError(t, err)
	require.NotNil(t, result.QuotaState)
	require.Equal(t, 12.5, result.QuotaState.TotalUsed)
	require.NoError(t, tx.Commit())
	require.NoError(t, mock.ExpectationsWereMet())
}
