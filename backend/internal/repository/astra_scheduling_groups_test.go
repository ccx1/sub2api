package repository

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func astraGroupTx(t *testing.T) (*sql.Tx, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, mock.ExpectationsWereMet()); _ = db.Close() })
	mock.ExpectBegin()
	tx, err := db.Begin()
	require.NoError(t, err)
	return tx, mock
}

func expectAstraTargets(mock sqlmock.Sqlmock, ids []int64) {
	mock.ExpectQuery("SELECT a.type").WithArgs(int64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"type", "shared", "consent", "privacy"}).AddRow("oauth", false, false, true))
	rows := sqlmock.NewRows([]string{"id", "platform", "status", "subscription_type", "is_exclusive", "is_shared_pool", "require_oauth_only", "exclusive_owner_user_id", "require_privacy_set"})
	for _, id := range ids {
		rows.AddRow(id, "openai", "active", "standard", false, false, false, nil, false)
	}
	mock.ExpectQuery("SELECT id,platform,status,subscription_type").WithArgs(pq.Array(ids)).WillReturnRows(rows)
}

func TestAstraGroupsJoinReadyThenRemoveOwnedAddition(t *testing.T) {
	state := astraActionState{Mode: "groups", GroupIDs: []int64{11}}
	now := time.Now().UTC()
	tx, mock := astraGroupTx(t)
	expectAstraTargets(mock, state.GroupIDs)
	mock.ExpectQuery("INSERT INTO account_groups").WithArgs(int64(7), int64(11), 50, nil, nil).
		WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(now))
	changed, dirty, err := reconcileAstraGroups(context.Background(), tx, 7, &state, nil, true, false)
	require.NoError(t, err)
	require.True(t, changed)
	require.True(t, dirty)
	require.Nil(t, state.Memberships[0].Before)
	require.Equal(t, now, state.Memberships[0].After.CreatedAt)
	mock.ExpectCommit()
	require.NoError(t, tx.Commit())

	tx, mock = astraGroupTx(t)
	expectAstraTargets(mock, state.GroupIDs)
	mock.ExpectExec("DELETE FROM account_groups").WithArgs(int64(7), int64(11)).WillReturnResult(sqlmock.NewResult(0, 1))
	changed, _, err = reconcileAstraGroups(context.Background(), tx, 7, &state, []qualityGroup{*state.Memberships[0].After}, false, true)
	require.NoError(t, err)
	require.True(t, changed)
	require.Nil(t, state.Memberships[0].After)
	mock.ExpectCommit()
	require.NoError(t, tx.Commit())
}

func TestAstraGroupsUpgradeLegacyRemovedRetainsRestrictions(t *testing.T) {
	before := qualityGroup{AccountID: 7, GroupID: 11, Priority: 8, CreatedAt: time.Now().UTC(), AllowedModels: json.RawMessage(`["gpt-6-astra"]`)}
	state := astraActionState{Mode: "groups", GroupIDs: []int64{11}, Removed: []qualityGroup{before}}
	tx, mock := astraGroupTx(t)
	expectAstraTargets(mock, state.GroupIDs)
	mock.ExpectQuery("INSERT INTO account_groups").WithArgs(int64(7), int64(11), 8, before.CreatedAt, string(before.AllowedModels)).
		WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(before.CreatedAt))
	changed, dirty, err := reconcileAstraGroups(context.Background(), tx, 7, &state, nil, true, false)
	require.NoError(t, err)
	require.True(t, changed)
	require.True(t, dirty)
	require.Empty(t, state.Removed)
	require.True(t, astraMembershipEqual(&before, state.Memberships[0].After))
	mock.ExpectCommit()
	require.NoError(t, tx.Commit())
}

func TestAstraGroupsManualEditsConflictBeforeAnyWrite(t *testing.T) {
	original := qualityGroup{AccountID: 7, GroupID: 11, Priority: 8, CreatedAt: time.Now().UTC(), AllowedModels: json.RawMessage(`["gpt-6-astra"]`)}
	for name, mutate := range map[string]func(*qualityGroup){
		"priority":  func(g *qualityGroup) { g.Priority++ },
		"models":    func(g *qualityGroup) { g.AllowedModels = []byte(`["gpt-5"]`) },
		"recreated": func(g *qualityGroup) { g.CreatedAt = g.CreatedAt.Add(time.Second) },
	} {
		t.Run(name, func(t *testing.T) {
			current := original
			mutate(&current)
			state := astraActionState{Mode: "groups", GroupIDs: []int64{11}, Memberships: []astraGroupMembership{{GroupID: 11, Before: &original, After: &original}}}
			tx, mock := astraGroupTx(t)
			changed, _, err := reconcileAstraGroups(context.Background(), tx, 7, &state, []qualityGroup{current}, true, false)
			require.ErrorContains(t, err, "astra_restore_conflict")
			require.False(t, changed)
			mock.ExpectRollback()
			require.NoError(t, tx.Rollback())
		})
	}
}

func TestAstraGroupsLegacyManualRejoinConflict(t *testing.T) {
	before := qualityGroup{AccountID: 7, GroupID: 11, Priority: 50}
	state := astraActionState{Mode: "groups", GroupIDs: []int64{11}, Removed: []qualityGroup{before}}
	tx, mock := astraGroupTx(t)
	_, _, err := reconcileAstraGroups(context.Background(), tx, 7, &state, []qualityGroup{before}, true, false)
	require.ErrorContains(t, err, "astra_restore_conflict")
	mock.ExpectRollback()
	require.NoError(t, tx.Rollback())
}

func astraApplyFixture(t *testing.T, eligible, sched bool, extra string) (*accountRepository, sqlmock.Sqlmock, config.AstraRoutingSettings) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, mock.ExpectationsWereMet()); _ = db.Close() })
	settings := config.AstraRoutingSettings{AccountScheduling: true, SchedulingMode: "groups", SchedulingGroupIDs: []int64{11}, Revision: "fixture", CookiePool: config.CodexGatewayPinConfig{TargetAccountIDs: []int64{7}}}
	raw, err := json.Marshal(settings)
	require.NoError(t, err)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT value FROM settings").WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(string(raw)))
	mock.ExpectQuery("SELECT id FROM quality_admission_policy").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	mock.ExpectQuery("SELECT credentials").WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"mapping", "extra", "sched", "version", "eligible"}).AddRow(nil, extra, sched, time.Now(), eligible))
	mock.ExpectQuery("SELECT state FROM astra_scheduling_states").WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"state"}))
	return &accountRepository{sql: db}, mock, settings
}

func TestAstraGroupsRespectDisabledAndManagedAccounts(t *testing.T) {
	for _, tc := range []struct {
		name            string
		eligible, sched bool
		extra           string
	}{
		{"manual_disabled", true, false, "{}"}, {"inactive", false, true, "{}"},
		{"exclusive", true, true, `{"exclusive_mode":true}`},
		{"quality_precheck", true, true, `{"quality_admission_precheck":{"rule_id":1}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, mock, s := astraApplyFixture(t, tc.eligible, tc.sched, tc.extra)
			mock.ExpectRollback()
			result, err := repo.ApplyAstraScheduling(context.Background(), 7, s, true)
			require.Error(t, err)
			require.False(t, result.Allowed)
			require.False(t, result.Changed)
		})
	}
}

func TestAstraGroupsRollbackWhenOutboxFails(t *testing.T) {
	repo, mock, s := astraApplyFixture(t, true, true, "{}")
	mock.ExpectQuery("SELECT EXISTS").WithArgs(int64(7), pq.Array([]int64{11})).WillReturnRows(sqlmock.NewRows([]string{"protected"}).AddRow(false))
	mock.ExpectQuery("SELECT account_id,group_id").WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"account_id", "group_id", "priority", "created_at", "allowed_models"}))
	expectAstraTargets(mock, s.SchedulingGroupIDs)
	mock.ExpectQuery("INSERT INTO account_groups").WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(time.Now()))
	mock.ExpectQuery("UPDATE accounts SET updated_at").WillReturnRows(sqlmock.NewRows([]string{"updated_at"}).AddRow(time.Now()))
	failure := errors.New("outbox unavailable")
	mock.ExpectExec("INSERT INTO scheduler_outbox").WillReturnError(failure)
	mock.ExpectRollback()
	result, err := repo.ApplyAstraScheduling(context.Background(), 7, s, true)
	require.ErrorIs(t, err, failure)
	require.False(t, result.Changed)
	require.False(t, result.Allowed)
}

func TestAstraGroupsRollbackWhenSecondMembershipFails(t *testing.T) {
	tx, mock := astraGroupTx(t)
	state := astraActionState{Mode: "groups", GroupIDs: []int64{11, 12}}
	expectAstraTargets(mock, state.GroupIDs)
	mock.ExpectQuery("INSERT INTO account_groups").WithArgs(int64(7), int64(11), 50, nil, nil).
		WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(time.Now()))
	failure := errors.New("membership insert failed")
	mock.ExpectQuery("INSERT INTO account_groups").WithArgs(int64(7), int64(12), 50, nil, nil).WillReturnError(failure)
	changed, _, err := reconcileAstraGroups(context.Background(), tx, 7, &state, nil, true, false)
	require.ErrorIs(t, err, failure)
	require.False(t, changed)
	mock.ExpectRollback()
	require.NoError(t, tx.Rollback())
}

type astraGroupsOwnedStateArgument struct{}

func (astraGroupsOwnedStateArgument) Match(value driver.Value) bool {
	raw, ok := value.(string)
	if !ok {
		return false
	}
	var state astraActionState
	return json.Unmarshal([]byte(raw), &state) == nil && state.Mode == "groups" && len(state.Memberships) == 1 &&
		state.Memberships[0].GroupID == 11 && state.Memberships[0].Before == nil &&
		state.Memberships[0].After != nil && state.Memberships[0].After.AccountID == 7 &&
		state.Memberships[0].After.Priority == 50 && !state.Version.IsZero()
}

func TestAstraGroupsCommitMembershipOutboxAndOwnershipTogether(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "state_failure"}[fail], func(t *testing.T) {
			repo, mock, s := astraApplyFixture(t, true, true, "{}")
			mock.ExpectQuery("SELECT EXISTS").WithArgs(int64(7), pq.Array([]int64{11})).
				WillReturnRows(sqlmock.NewRows([]string{"protected"}).AddRow(false))
			mock.ExpectQuery("SELECT account_id,group_id").WithArgs(int64(7)).
				WillReturnRows(sqlmock.NewRows([]string{"account_id", "group_id", "priority", "created_at", "allowed_models"}))
			expectAstraTargets(mock, s.SchedulingGroupIDs)
			mock.ExpectQuery("INSERT INTO account_groups").WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(time.Now()))
			mock.ExpectQuery("UPDATE accounts SET updated_at").WillReturnRows(sqlmock.NewRows([]string{"updated_at"}).AddRow(time.Now()))
			mock.ExpectExec("INSERT INTO scheduler_outbox").WillReturnResult(sqlmock.NewResult(1, 1))
			write := mock.ExpectExec("INSERT INTO astra_scheduling_states").WithArgs(int64(7), astraGroupsOwnedStateArgument{})
			if fail {
				write.WillReturnError(errors.New("state unavailable"))
				mock.ExpectRollback()
			} else {
				write.WillReturnResult(sqlmock.NewResult(1, 1))
				mock.ExpectCommit()
			}
			result, err := repo.ApplyAstraScheduling(context.Background(), 7, s, true)
			if fail {
				require.Error(t, err)
				require.False(t, result.Changed)
				require.False(t, result.Allowed)
			} else {
				require.NoError(t, err)
				require.True(t, result.Changed)
				require.True(t, result.Allowed)
			}
		})
	}
}
