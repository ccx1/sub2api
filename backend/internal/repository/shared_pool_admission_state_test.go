//go:build unit

package repository

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type admissionStateMarkerArgument struct{}

func (admissionStateMarkerArgument) Match(value driver.Value) bool {
	text, ok := value.(string)
	if !ok {
		return false
	}
	var patch map[string]json.RawMessage
	if json.Unmarshal([]byte(text), &patch) != nil {
		return false
	}
	var marker service.QualityAdmissionPrecheck
	return json.Unmarshal(patch[service.QualityAdmissionPrecheckExtraKey], &marker) == nil &&
		marker.RuleID == 9 && marker.Generation == 2 && len(marker.OriginalGroupIDs) == 1 && marker.OriginalGroupIDs[0] == 11
}

func TestSharedAdmissionFirstEnablePersistsOriginalDestinationAtomically(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "commit", true: "outbox rollback"}[fail], func(t *testing.T) {
			repo, mock := newSharedDailyCooldownRepository(t)
			state := service.SharedPoolAccountState{OwnerID: 7, Enabled: new(true), GroupIDs: &[]int64{30},
				AdmissionPrecheck: &service.QualityAdmissionPrecheck{RuleID: 9, Generation: 2, OriginalGroupIDs: []int64{11}}}
			mock.ExpectBegin()
			expectAdmissionPrecheckLock(mock)
			mock.ExpectQuery("(?s)SELECT a.id FROM accounts a JOIN shared_pool_accounts.*FOR UPDATE OF a,s").WithArgs(int64(41), int64(7)).
				WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(41))
			mock.ExpectQuery("SELECT s.admin_disabled,s.assigned,a.extra").WithArgs(int64(41)).
				WillReturnRows(sqlmock.NewRows([]string{"admin_disabled", "assigned", "extra"}).AddRow(false, false, []byte(`{"shared_pool_dispatch_consent":true}`)))
			mock.ExpectQuery("SELECT group_id FROM account_groups").WithArgs(int64(41)).WillReturnRows(sqlmock.NewRows([]string{"group_id"}))
			expectAdmissionPrecheckRule(t, mock, admissionFenceTestRule(30))
			expectSharedInitialAccountKind(mock)
			mock.ExpectQuery("(?s)SELECT .*is_shared_pool.*FROM groups.*FOR SHARE").WithArgs(int64(30), "openai", "oauth", true, false).
				WillReturnRows(sqlmock.NewRows([]string{"valid"}).AddRow(true))
			mock.ExpectExec("DELETE FROM account_groups").WithArgs(int64(41), "{30}").WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectExec("INSERT INTO account_groups").WithArgs(int64(41), int64(30)).WillReturnResult(sqlmock.NewResult(1, 1))
			mock.ExpectExec("UPDATE shared_pool_accounts SET enabled=").WithArgs(int64(41), true, nil, true).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("UPDATE accounts a SET extra=").WithArgs(int64(41), admissionStateMarkerArgument{}).WillReturnResult(sqlmock.NewResult(0, 1))
			expectAdmissionCandidateRegistration(mock, 41, 30, 11).WillReturnResult(sqlmock.NewResult(1, 1))
			outbox := mock.ExpectExec("INSERT INTO scheduler_outbox").WithArgs(service.SchedulerOutboxEventAccountChanged, int64(41), nil, sqlmock.AnyArg(), sqlmock.AnyArg())
			if fail {
				outbox.WillReturnError(errors.New("fixture admission outbox failure"))
				mock.ExpectRollback()
			} else {
				outbox.WillReturnResult(sqlmock.NewResult(1, 1))
				mock.ExpectCommit()
			}
			err := repo.SetSharedAccountState(context.Background(), 41, state)
			if fail {
				require.ErrorContains(t, err, "fixture admission outbox failure")
			} else {
				require.NoError(t, err)
			}
		})
	}
}
