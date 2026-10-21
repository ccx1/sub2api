package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestVM2APIFinishWorkSeparatesHealthAndSyncResult(t *testing.T) {
	for _, test := range []struct {
		name, state, observed          string
		retryable, preserve, recovered bool
		mirrorChanged                  bool
	}{
		{"rate_limit_ready", "ready", "ready", true, true, false, false},
		{"initial_retry", "retrying", "retrying", true, false, false, true},
		{"blocked", "error", "error", false, false, false, true},
		{"blocked_mirror_already_demoted", "error", "error", false, false, false, false},
		{"recovered", "retrying", "ready", true, false, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			raw, err := json.Marshal(service.VM2APISyncError{Code: "test", Message: "safe", Retryable: test.retryable, PreserveReady: test.preserve, Recovered: test.recovered})
			require.NoError(t, err)
			mock.ExpectBegin()
			mock.ExpectExec(`SELECT id FROM accounts WHERE id=\$1 FOR UPDATE`).WithArgs(int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery(`(?s)UPDATE vm2api_account_bindings SET lease_owner=.*attempts=CASE WHEN \$7 THEN 0.*WHEN \$6='ready' AND observed_state='ready'.*lease_until>NOW\(\).*RETURNING observed_state`).
				WithArgs(int64(7), int64(3), "worker", float64(30), string(raw), test.state, test.recovered).
				WillReturnRows(sqlmock.NewRows([]string{"observed_state"}).AddRow(test.observed))
			if test.observed != "ready" {
				affected := int64(0)
				if test.mirrorChanged {
					affected = 1
				}
				// 绑定离开 ready 时同事务降级调度镜像；镜像已是同一状态则不重复发调度事件。
				mock.ExpectExec(`(?s)UPDATE accounts SET extra=COALESCE\(extra,'\{\}'::jsonb\)\|\|jsonb_build_object\('vm2api_state',\$2::text\).*COALESCE\(extra->>'vm2api_state',''\)<>\$2`).
					WithArgs(int64(7), test.observed).WillReturnResult(sqlmock.NewResult(0, affected))
				if test.mirrorChanged {
					mock.ExpectExec(`INSERT INTO scheduler_outbox`).WithArgs(service.SchedulerOutboxEventAccountChanged, int64(7), nil, nil, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
				}
			}
			mock.ExpectCommit()
			err = NewVM2APIRepository(db).FinishWork(context.Background(), service.VM2APILease{AccountID: 7, Generation: 3, WorkerID: "worker"}, 30*time.Second, string(raw))
			require.NoError(t, err)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestVM2APIFinishWorkRejectsExpiredOrStaleLease(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT id FROM accounts WHERE id=\$1 FOR UPDATE`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`(?s)UPDATE vm2api_account_bindings.*generation=\$2 AND lease_owner=\$3 AND lease_until>NOW\(\).*RETURNING observed_state`).
		WillReturnRows(sqlmock.NewRows([]string{"observed_state"}))
	mock.ExpectRollback()
	err = NewVM2APIRepository(db).FinishWork(context.Background(), service.VM2APILease{}, time.Minute, "")
	require.ErrorIs(t, err, service.ErrVM2APIChanged)
	require.NoError(t, mock.ExpectationsWereMet())
}
