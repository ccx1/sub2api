//go:build unit

package repository

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func expectAdmissionPrecheckLock(mock sqlmock.Sqlmock) {
	mock.ExpectQuery(`SELECT id FROM quality_admission_policy WHERE id=1 FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
}

func expectAdmissionPrecheckRule(t *testing.T, mock sqlmock.Sqlmock, p *service.QualityAdmissionPolicy) {
	t.Helper()
	rows := sqlmock.NewRows([]string{"id", "config"})
	if p != nil {
		raw, err := json.Marshal(p)
		require.NoError(t, err)
		rows.AddRow(p.ID, raw)
	}
	mock.ExpectQuery(`SELECT id,config FROM quality_admission_rules WHERE deleted_at IS NULL AND id=\$1`).WithArgs(int64(9)).WillReturnRows(rows)
}

func admissionFenceTestRule(source int64) *service.QualityAdmissionPolicy {
	return &service.QualityAdmissionPolicy{ID: 9, Generation: 2, SourceGroupID: source, Enabled: true, PrecheckEnabled: true}
}

type admissionCandidateMarkerArgument struct{ source, original int64 }

func (a admissionCandidateMarkerArgument) Match(value driver.Value) bool {
	raw, ok := value.(string)
	if !ok {
		return false
	}
	var membership admissionMembership
	return json.Unmarshal([]byte(raw), &membership) == nil && membership.Captured && membership.Prechecked &&
		membership.Source != nil && membership.Source.GroupID == a.source && len(membership.Original) == 1 && membership.Original[0].GroupID == a.original
}

func expectAdmissionCandidateRegistration(mock sqlmock.Sqlmock, id, source, original int64) *sqlmock.ExpectedExec {
	mock.ExpectQuery(`SELECT ag.group_id,ag.priority,ag.allowed_models,ag.created_at,a.priority`).WithArgs(id).
		WillReturnRows(sqlmock.NewRows([]string{"group_id", "priority", "allowed_models", "created_at", "account_priority"}).AddRow(source, 50, nil, time.Now().UTC(), 50))
	return mock.ExpectExec(`INSERT INTO quality_admission_candidates`).WithArgs(id, int64(9), int64(2), admissionCandidateMarkerArgument{source, original})
}

func TestAdmissionPrecheckSharedCreateFencesStaleRule(t *testing.T) {
	for _, kind := range []string{"generation", "deleted", "disabled", "precheck disabled", "source changed", "match changed"} {
		t.Run(kind, func(t *testing.T) {
			f := newSharedImportFixture(t)
			f.account.Extra[service.QualityAdmissionPrecheckExtraKey] = service.QualityAdmissionPrecheck{RuleID: 9, Generation: 2, OriginalGroupIDs: []int64{12}}
			rule := admissionFenceTestRule(11)
			switch kind {
			case "generation":
				rule.Generation = 3
			case "deleted":
				rule = nil
			case "disabled":
				rule.Enabled = false
			case "precheck disabled":
				rule.PrecheckEnabled = false
			case "source changed":
				rule.SourceGroupID = 13
			case "match changed":
				rule.MatchGroupIDs = []int64{99}
			}
			f.mock.ExpectBegin()
			expectAdmissionPrecheckLock(f.mock)
			expectAdmissionPrecheckRule(t, f.mock, rule)
			f.mock.ExpectRollback()
			err := f.repo.CreateSharedAccount(context.Background(), f.account, 7, "fixture")
			require.ErrorContains(t, err, "QUALITY_ADMISSION_PRECHECK_CHANGED")
			require.Zero(t, f.account.ID)
		})
	}
}

func TestAdmissionPrecheckSharedCreatePersistsCandidateAtomically(t *testing.T) {
	for _, failure := range []string{"", "candidate", "outbox"} {
		t.Run("stage_"+failure, func(t *testing.T) {
			f := newSharedImportFixture(t)
			f.group.IsExclusive = false
			f.account.Extra[service.QualityAdmissionPrecheckExtraKey] = service.QualityAdmissionPrecheck{RuleID: 9, Generation: 2, OriginalGroupIDs: []int64{12}}
			f.mock.ExpectBegin()
			expectAdmissionPrecheckLock(f.mock)
			expectAdmissionPrecheckRule(t, f.mock, admissionFenceTestRule(11))
			expectSharedImportGroup(f.mock, f.group)
			expectSharedCredentialAbsent(f.mock)
			expectOAuthInitialPolicyDisabled(f.mock)
			f.mock.ExpectQuery(`INSERT INTO "accounts"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(41))
			f.mock.ExpectExec(`INSERT INTO shared_pool_accounts`).WithArgs(int64(41), int64(7), "fixture", true, true).WillReturnResult(sqlmock.NewResult(1, 1))
			f.mock.ExpectExec(`INSERT INTO "account_groups"`).WithArgs(50, sqlmock.AnyArg(), int64(41), int64(11)).WillReturnResult(sqlmock.NewResult(1, 1))
			candidate := expectAdmissionCandidateRegistration(f.mock, 41, 11, 12)
			if failure == "candidate" {
				candidate.WillReturnError(errors.New("fixture candidate failure"))
				f.mock.ExpectRollback()
			} else {
				candidate.WillReturnResult(sqlmock.NewResult(1, 1))
				outbox := f.mock.ExpectExec(`INSERT INTO scheduler_outbox`).WithArgs(service.SchedulerOutboxEventAccountChanged, int64(41), nil, sqlmock.AnyArg(), sqlmock.AnyArg())
				if failure == "outbox" {
					outbox.WillReturnError(errors.New("fixture outbox failure"))
					f.mock.ExpectRollback()
				} else {
					outbox.WillReturnResult(sqlmock.NewResult(1, 1))
					f.mock.ExpectCommit()
				}
			}
			err := f.repo.CreateSharedAccount(context.Background(), f.account, 7, "fixture")
			if failure != "" {
				require.ErrorContains(t, err, "fixture "+failure+" failure")
			} else {
				require.NoError(t, err)
				require.Equal(t, int64(41), f.account.ID)
			}
		})
	}
}

func TestAdmissionPrecheckAdminCreatePersistsCandidateAtomically(t *testing.T) {
	for _, failure := range []string{"", "candidate", "outbox"} {
		t.Run("stage_"+failure, func(t *testing.T) {
			f := newSharedImportFixture(t)
			f.account.Extra = map[string]any{service.QualityAdmissionPrecheckExtraKey: service.QualityAdmissionPrecheck{RuleID: 9, Generation: 2, OriginalGroupIDs: []int64{12}}}
			repo := &accountRepository{client: f.repo.client, sql: f.repo.db}
			f.mock.ExpectBegin()
			expectAdmissionPrecheckLock(f.mock)
			expectAdmissionPrecheckRule(t, f.mock, admissionFenceTestRule(11))
			f.mock.ExpectQuery(`(?s)SELECT id FROM groups.*FOR SHARE`).WithArgs("{11}").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(11))
			expectOAuthInitialPolicyDisabled(f.mock)
			f.mock.ExpectQuery(`INSERT INTO "accounts"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(41))
			f.mock.ExpectExec(`INSERT INTO "account_groups"`).WillReturnResult(sqlmock.NewResult(1, 1))
			candidate := expectAdmissionCandidateRegistration(f.mock, 41, 11, 12)
			if failure == "candidate" {
				candidate.WillReturnError(errors.New("fixture candidate failure"))
				f.mock.ExpectRollback()
			} else {
				candidate.WillReturnResult(sqlmock.NewResult(1, 1))
				outbox := f.mock.ExpectExec(`INSERT INTO scheduler_outbox`)
				if failure == "outbox" {
					outbox.WillReturnError(errors.New("fixture outbox failure"))
					f.mock.ExpectRollback()
				} else {
					outbox.WillReturnResult(sqlmock.NewResult(1, 1))
					f.mock.ExpectCommit()
				}
			}
			err := repo.CreateWithAccountGroups(context.Background(), f.account, []service.AccountGroup{{GroupID: 11, Priority: 50}})
			if failure != "" {
				require.ErrorContains(t, err, "fixture "+failure+" failure")
			} else {
				require.NoError(t, err)
			}
		})
	}
}
