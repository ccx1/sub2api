package lottery

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"sync"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/stretchr/testify/require"
)

var testTime = time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

type testRewards struct {
	mu           sync.Mutex
	client       *ent.Client
	grantErr     error
	calls, after int
	write        bool
}

func (r *testRewards) ValidatePrize(_ context.Context, p Prize) (Prize, error) { return p, nil }
func (r *testRewards) Grant(ctx context.Context, g RewardGrant) error {
	r.mu.Lock()
	r.calls++
	r.mu.Unlock()
	if r.write {
		tx := ent.TxFromContext(ctx)
		if tx == nil {
			return errors.New("reward escaped transaction")
		}
		if _, err := tx.Client().ExecContext(ctx, `UPDATE users SET balance=balance+$1 WHERE id=$2`, g.Prize.Amount, g.UserID); err != nil {
			return err
		}
	}
	return r.grantErr
}
func (r *testRewards) AfterCommit(ctx context.Context, _ int64, _ []Prize) {
	if ent.TxFromContext(ctx) != nil {
		panic("cache invalidation inside transaction")
	}
	r.mu.Lock()
	r.after++
	r.mu.Unlock()
}

func testService(t *testing.T) (*Service, sqlmock.Sqlmock, *testRewards) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	rewards := &testRewards{client: client}
	s := NewService(client, db, rewards)
	s.now = func() time.Time { return testTime }
	s.random = func() (int, error) { return 0, nil }
	t.Cleanup(func() { require.NoError(t, mock.ExpectationsWereMet()); _ = db.Close() })
	return s, mock, rewards
}

func testConfig(prize Prize) Config {
	return Config{Version: 1, Enabled: true, Title: "幸运抽奖", RechargeBasis: "lifetime", ThresholdCNY: 50, FragmentRule: FragmentRule{Version: 1, Required: 20, Balance: 1}, Prizes: []Prize{prize}}
}

func expectConfig(mock sqlmock.Sqlmock, cfg Config, lock bool) {
	raw, _ := json.Marshal(cfg)
	query := `SELECT version,config FROM lottery_config WHERE id=1`
	if lock {
		query += " FOR UPDATE"
	}
	mock.ExpectQuery(regexp.QuoteMeta(query)).WillReturnRows(sqlmock.NewRows([]string{"version", "config"}).AddRow(cfg.Version, string(raw)))
}

func expectClaim(mock sqlmock.Sqlmock, kind string, actor int64, key string, payload any, result any) {
	kh, rh, _ := operationHashes(key, payload)
	mock.ExpectExec(`INSERT INTO lottery_operations`).WithArgs(sqlmock.AnyArg(), kind, actor, kh, rh).WillReturnResult(sqlmock.NewResult(0, 1))
	var raw any
	if result != nil {
		v, _ := json.Marshal(result)
		raw = string(v)
	}
	mock.ExpectQuery(`SELECT id,request_hash,result FROM lottery_operations`).WithArgs(kind, actor, kh).WillReturnRows(sqlmock.NewRows([]string{"id", "request_hash", "result"}).AddRow("operation-1", rh, raw))
}

func expectUser(mock sqlmock.Sqlmock, id int64, lock bool) {
	query := `SELECT email FROM users WHERE id=$1 AND deleted_at IS NULL AND status='active'`
	if lock {
		query += " FOR NO KEY UPDATE"
	}
	mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs(id).WillReturnRows(sqlmock.NewRows([]string{"email"}).AddRow("alice@example.com"))
}

func expectAccount(mock sqlmock.Sqlmock, id, granted, used, fragments int64, lock bool) {
	if lock {
		mock.ExpectExec(`INSERT INTO lottery_accounts`).WithArgs(id).WillReturnResult(sqlmock.NewResult(0, 1))
	}
	query := `SELECT granted_chances,used_chances,fragments,exchanged_balance FROM lottery_accounts WHERE user_id=$1`
	if lock {
		query += " FOR UPDATE"
	}
	mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs(id).WillReturnRows(sqlmock.NewRows([]string{"granted", "used", "fragments", "exchanged"}).AddRow(granted, used, fragments, 0))
}

func expectRecharge(mock sqlmock.Sqlmock, id int64, rows *sqlmock.Rows) {
	if rows == nil {
		rows = sqlmock.NewRows([]string{"amount", "pay", "fee", "refund", "status", "refund_at", "snapshot"})
	}
	mock.ExpectQuery(`SELECT amount::text,pay_amount::text,fee_rate::text,refund_amount::text,status,refund_at,provider_snapshot`).WithArgs(id).WillReturnRows(rows)
}

func drawRows(record DrawRecord) *sqlmock.Rows {
	raw, _ := json.Marshal(record.Prize)
	return sqlmock.NewRows([]string{"id", "batch_id", "user_id", "masked_account", "drawn_at", "prize", "won", "status", "error", "config_version"}).AddRow(record.ID, record.BatchID, record.UserID, record.MaskedAccount, record.DrawnAt, string(raw), record.Won, record.Status, record.Error, record.ConfigVersion)
}

func expectRecord(mock sqlmock.Sqlmock, record DrawRecord, lock bool) {
	query := `SELECT ` + drawColumns + ` FROM lottery_draws WHERE id=$1`
	if lock {
		query += " FOR UPDATE"
	}
	mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs(record.ID).WillReturnRows(drawRows(record))
}

func ignoreCurrentRefresh(mock sqlmock.Sqlmock, userID int64) {
	mock.ExpectQuery(`SELECT email FROM users`).WithArgs(userID).WillReturnError(sql.ErrConnDone)
}

func expectFragmentConfigSave(mock sqlmock.Sqlmock) {
	mock.ExpectExec(`UPDATE lottery_fragment_types SET enabled=FALSE`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO lottery_fragment_types`).WithArgs(DefaultFragmentID, DefaultFragmentName, "", true).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT rule_id,version,rule FROM lottery_fragment_rule_versions FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id", "version", "rule"}))
	mock.ExpectExec(`INSERT INTO lottery_fragment_rule_versions`).WillReturnResult(sqlmock.NewResult(0, 1))
}
