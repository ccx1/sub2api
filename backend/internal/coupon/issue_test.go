package coupon

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func beginIssue(t *testing.T, maxIssues, issued, userLimit int) (sqlmock.Sqlmock, *sql.Tx) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, mock.ExpectationsWereMet())
		_ = db.Close()
	})
	mock.ExpectBegin()
	tx, err := db.Begin()
	require.NoError(t, err)
	mock.ExpectExec("SELECT id FROM users .*FOR NO KEY UPDATE").WithArgs(7).WillReturnResult(sqlmock.NewResult(0, 1))
	columns := []string{"id", "name", "kind", "currency", "min_amount", "value", "max_discount", "valid_days", "stackable", "enabled", "max_issues", "per_user_limit", "issued_count"}
	mock.ExpectQuery("SELECT .* FROM recharge_coupon_templates .*FOR UPDATE").WithArgs(2).
		WillReturnRows(sqlmock.NewRows(columns).AddRow(2, "gift", "fixed", "USD", 10, 3, 0, 5, false, true, maxIssues, userLimit, issued))
	return mock, tx
}

func TestIssueReplaysPreviousCouponEvenAtCap(t *testing.T) {
	mock, tx := beginIssue(t, 1, 1, 1)
	mock.ExpectQuery("SELECT id,user_id,template_id FROM user_recharge_coupons").WithArgs("batch:0").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "template_id"}).AddRow(52, 7, 2))
	ids, err := Issue(context.Background(), tx, 2, 7, 1, "admin", "batch", time.Now())
	require.NoError(t, err)
	require.Equal(t, []int64{52}, ids)
	mock.ExpectCommit()
	require.NoError(t, tx.Commit())
}

func TestIssueChecksOriginalOwnerBeforeReplaying(t *testing.T) {
	mock, tx := beginIssue(t, 0, 1, 0)
	mock.ExpectQuery("SELECT id,user_id,template_id FROM user_recharge_coupons").WithArgs("batch:0").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "template_id"}).AddRow(52, 17, 2))
	_, err := Issue(context.Background(), tx, 2, 7, 1, "admin", "batch", time.Now())
	require.ErrorIs(t, err, ErrInvalid)
	mock.ExpectRollback()
	require.NoError(t, tx.Rollback())
}

func TestIssueChecksUserQuotaBeforeInsert(t *testing.T) {
	mock, tx := beginIssue(t, 0, 7, 3)
	mock.ExpectQuery("SELECT id,user_id,template_id FROM user_recharge_coupons").WithArgs("batch:0").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "template_id"}))
	mock.ExpectQuery("SELECT COUNT.* FROM user_recharge_coupons").WithArgs(2, 7).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))
	_, err := Issue(context.Background(), tx, 2, 7, 1, "admin", "batch", time.Now())
	require.ErrorIs(t, err, ErrLimit)
	mock.ExpectRollback()
	require.NoError(t, tx.Rollback())
}

func TestIssueReturnsInsertFailureForCallerRollback(t *testing.T) {
	mock, tx := beginIssue(t, 1, 0, 0)
	at := time.Date(2026, 6, 1, 12, 30, 0, 0, time.UTC)
	mock.ExpectQuery("SELECT id,user_id,template_id FROM user_recharge_coupons").WithArgs("batch:0").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "template_id"}))
	failure := errors.New("insert interrupted")
	mock.ExpectQuery("INSERT INTO user_recharge_coupons").
		WithArgs(2, 7, sqlmock.AnyArg(), "admin", "batch:0", at.AddDate(0, 0, 5), at).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(42).RowError(0, failure))
	_, err := Issue(context.Background(), tx, 2, 7, 1, "admin", "batch", at)
	require.ErrorIs(t, err, failure)
	mock.ExpectRollback()
	require.NoError(t, tx.Rollback())
}

func TestIssueBatchRespectsCapAfterFirstInsert(t *testing.T) {
	mock, tx := beginIssue(t, 1, 0, 0)
	at := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	none := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"id", "user_id", "template_id"})
	}
	mock.ExpectQuery("SELECT id,user_id,template_id FROM user_recharge_coupons").WithArgs("batch:0").
		WillReturnRows(none())
	mock.ExpectQuery("INSERT INTO user_recharge_coupons").
		WithArgs(2, 7, sqlmock.AnyArg(), "admin", "batch:0", at.AddDate(0, 0, 5), at).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(41))
	mock.ExpectExec("UPDATE recharge_coupon_templates SET issued_count=issued_count\\+1").WithArgs(2).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT id,user_id,template_id FROM user_recharge_coupons").WithArgs("batch:1").
		WillReturnRows(none())
	ids, err := Issue(context.Background(), tx, 2, 7, 2, "admin", "batch", at)
	require.ErrorIs(t, err, ErrLimit)
	require.Nil(t, ids)
	mock.ExpectRollback()
	require.NoError(t, tx.Rollback())
}
