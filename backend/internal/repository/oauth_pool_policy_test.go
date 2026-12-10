//go:build unit

package repository

import (
	"context"
	"encoding/json"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestOAuthPoolPolicyTransactionFailureRollsBackStateAndAction(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	repo := &accountRepository{sql: db}
	now := time.Now().UTC()
	cfg := service.DefaultOAuthPoolPolicyConfig()
	cfg.Enabled = true
	cfg.ObserveOnly = false
	cfg.TriggerSeconds = 0
	cfg.CooldownSeconds = 0
	cfg.Revision = "policy-1"
	cfg.TargetAccountIDs = []int64{8}
	cfg.TargetVersions = map[int64]time.Time{8: now}
	raw, err := json.Marshal(service.OAuthPoolPolicyStored{OAuthPoolPolicyConfig: cfg, Versions: cfg.TargetVersions})
	require.NoError(t, err)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT value FROM settings.*FOR SHARE").WithArgs(service.OAuthPoolPolicySettingKey).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(string(raw)))
	mock.ExpectExec("INSERT INTO settings").WithArgs(service.OAuthPoolRuntimeSettingKey).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT value FROM settings.*FOR UPDATE").WithArgs(service.OAuthPoolRuntimeSettingKey).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow("{}"))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id FROM accounts WHERE id=$1 FOR UPDATE")).WithArgs(int64(8)).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(8))
	mock.ExpectQuery(regexp.QuoteMeta("UPDATE accounts SET schedulable=$3,updated_at=$4")).WithArgs(int64(8), now, true, sqlmock.AnyArg()).WillReturnError(context.DeadlineExceeded)
	mock.ExpectRollback()
	account := &service.Account{ID: 8, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Status: service.StatusActive, UpdatedAt: now}
	_, err = repo.RunOAuthPoolCycle(context.Background(), cfg, service.OAuthPoolObservation{At: now, InventoryOK: true, Total: 1}, []*service.Account{account})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestOAuthPoolPolicyPendingTimerFencesAutomaticResume(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	repo := &accountRepository{sql: db}
	now := time.Now().UTC()
	cfg := service.DefaultOAuthPoolPolicyConfig()
	cfg.Enabled = true
	cfg.ObserveOnly = false
	cfg.RecoverySeconds = 0
	cfg.CooldownSeconds = 0
	cfg.Revision = "pause"
	cfg.TargetAccountIDs = []int64{8}
	policy, err := json.Marshal(service.OAuthPoolPolicyStored{OAuthPoolPolicyConfig: cfg})
	require.NoError(t, err)
	state := service.OAuthPoolState{Revision: cfg.Revision, Owned: map[int64]time.Time{8: now}, ResumeAt: map[int64]time.Time{8: now.Add(-time.Minute)}}
	runtime, err := json.Marshal(state)
	require.NoError(t, err)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT value FROM settings.*FOR SHARE").WithArgs(service.OAuthPoolPolicySettingKey).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(string(policy)))
	mock.ExpectExec("INSERT INTO settings").WithArgs(service.OAuthPoolRuntimeSettingKey).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT value FROM settings.*FOR UPDATE").WithArgs(service.OAuthPoolRuntimeSettingKey).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(string(runtime)))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id FROM accounts WHERE id=$1 FOR UPDATE")).WithArgs(int64(8)).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(8))
	mock.ExpectQuery("(?s)UPDATE accounts SET schedulable=.*NOT EXISTS.*account_schedulable_timers.*status='pending'").WithArgs(int64(8), now, true, sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"updated_at"}))
	mock.ExpectExec("UPDATE settings SET value").WithArgs(service.OAuthPoolRuntimeSettingKey, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	got, err := repo.RunOAuthPoolCycle(context.Background(), cfg, service.OAuthPoolObservation{At: now, InventoryOK: true, Total: 2, Available: 2}, nil)
	require.NoError(t, err)
	require.Empty(t, got.Owned)
	require.Empty(t, got.ResumeAt)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestOAuthPoolPolicyMetricUsesBoundParametersAndFiniteCount(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	repo := &accountRepository{sql: db}
	end := time.Now()
	start := end.Add(-time.Minute)
	mock.ExpectQuery("(?s)WITH successes AS .*AND NOT stream.*report_metadata->>'stream_error'='true'").WithArgs(start, end, sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"success", "failed"}).AddRow(8, 2))
	rate, samples, err := repo.OAuthPoolMetric(context.Background(), []int64{7}, start, end)
	require.NoError(t, err)
	require.EqualValues(t, 10, samples)
	require.Equal(t, 80.0, rate)
	require.NoError(t, mock.ExpectationsWereMet())
}
