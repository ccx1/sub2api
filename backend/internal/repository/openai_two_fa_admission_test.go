//go:build unit

package repository

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestTwoFAAdmissionPassCommitsWithOutboxAndRollsBackOnFailure(t *testing.T) {
	for _, failure := range []bool{false, true} {
		t.Run(map[bool]string{false: "commit", true: "outbox_failure"}[failure], func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			p := service.DefaultOpenAITwoFAAdmissionConfig()
			p.Enabled, p.IsolationGroupID = true, 44
			version := time.Now().UTC().Truncate(time.Microsecond)
			state := service.OpenAITwoFAAdmissionState{Policy: p, Phase: "pending", PlanID: 7, AccountVersion: version, PassStreak: 5}
			raw, err := json.Marshal(state)
			require.NoError(t, err)
			plan := &service.ScheduledTestPlan{ID: 7, AccountID: 42, UpdatedAt: version, PelicanConfig: &service.PelicanTestConfig{Quality: &service.QualityPolicy{Action: service.QualityActionOpenAITwoFAAdmission, Admission: &p}}}
			until := version.Add(15 * time.Minute)
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT enabled AND").WithArgs(int64(7), version, until).WillReturnRows(sqlmock.NewRows([]string{"valid"}).AddRow(true))
			mock.ExpectQuery("SELECT COALESCE").WithArgs(int64(42)).WillReturnRows(sqlmock.NewRows([]string{"extra", "status", "platform", "type", "parent", "schedulable", "updated_at", "expired", "concurrency", "groups"}).AddRow(raw, "active", "openai", "oauth", nil, false, version.Add(time.Second), false, 1, []byte(`[]`)))
			mock.ExpectExec("UPDATE accounts SET").WithArgs(int64(42), sqlmock.AnyArg(), true, 2, false, false, (*bool)(nil), sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
			if failure {
				mock.ExpectExec("INSERT INTO scheduler_outbox").WillReturnError(errors.New("outbox unavailable"))
				mock.ExpectRollback()
			} else {
				mock.ExpectExec("INSERT INTO scheduler_outbox").WillReturnResult(sqlmock.NewResult(1, 1))
				mock.ExpectCommit()
			}
			repo := &scheduledTestPlanRepository{db: db}
			action, err := repo.ApplyQualityOutcome(t.Context(), plan, until, "passed")
			if failure {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.Equal(t, "admission_passed", action)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestTwoFAAdmissionKeepsManualEditsAndExpiry(t *testing.T) {
	for _, name := range []string{"manual_change", "expired", "inactive", "stale_policy"} {
		t.Run(name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			mock.ExpectBegin()
			tx, err := db.Begin()
			require.NoError(t, err)
			p := service.DefaultOpenAITwoFAAdmissionConfig()
			p.Enabled, p.IsolationGroupID, p.PassCount = true, 44, 1
			version := time.Now().UTC().Truncate(time.Microsecond)
			state := service.OpenAITwoFAAdmissionState{Policy: p, Phase: "pending", PlanID: 7, AccountVersion: version}
			current, status, expired := version, "active", false
			if name == "manual_change" {
				current = version.Add(time.Second)
				state.Phase = "manual_override"
			}
			if name == "expired" {
				expired = true
			}
			if name == "inactive" {
				status = "disabled"
			}
			if name == "stale_policy" {
				state.Policy.PassCount++
			}
			raw, err := json.Marshal(state)
			require.NoError(t, err)
			mock.ExpectQuery("SELECT COALESCE").WithArgs(int64(42)).WillReturnRows(sqlmock.NewRows([]string{"extra", "status", "platform", "type", "parent", "schedulable", "updated_at", "expired", "concurrency", "groups"}).AddRow(raw, status, "openai", "oauth", nil, false, current, expired, 1, []byte(`[]`)))
			if name == "expired" || name == "inactive" {
				mock.ExpectExec("UPDATE accounts SET").WithArgs(int64(42), sqlmock.AnyArg(), false, 2, false, false, (*bool)(nil), sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
			}
			plan := &service.ScheduledTestPlan{ID: 7, AccountID: 42, PelicanConfig: &service.PelicanTestConfig{Quality: &service.QualityPolicy{Admission: &p}}}
			action, err := applyOpenAITwoFAAdmissionOutcome(t.Context(), tx, plan, time.Now().Add(15*time.Minute), "passed")
			require.NoError(t, err)
			if name == "expired" || name == "inactive" {
				require.Equal(t, "observed", action)
			} else {
				require.Equal(t, "admission_conflict", action)
			}
			mock.ExpectRollback()
			require.NoError(t, tx.Rollback())
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
