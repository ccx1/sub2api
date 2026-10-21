package repository

import (
	"context"
	"database/sql"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestAstraGroupsTargetCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		group                 service.Group
		kind                  string
		shared, consent, want bool
	}{
		{"regular", service.Group{Platform: "openai", Status: "active"}, "oauth", false, false, true},
		{"composite", service.Group{Platform: "composite", Status: "active"}, "oauth", false, false, true},
		{"other_platform", service.Group{Platform: "anthropic", Status: "active"}, "oauth", false, false, false},
		{"inactive", service.Group{Platform: "openai", Status: "disabled"}, "oauth", false, false, false},
		{"private", service.Group{Platform: "openai", Status: "active", ExclusiveOwnerUserID: astraInt64(8)}, "oauth", false, false, false},
		{"exclusive", service.Group{Platform: "openai", Status: "active", IsExclusive: true}, "oauth", false, false, false},
		{"oauth_only", service.Group{Platform: "openai", Status: "active", RequireOAuthOnly: true}, "setup-token", false, false, false},
		{"shared_without_consent", service.Group{Platform: "openai", Status: "active", SubscriptionType: "standard"}, "oauth", true, false, false},
		{"shared_pool", service.Group{Platform: "openai", Status: "active", IsSharedPool: true, SubscriptionType: "standard"}, "oauth", true, false, true},
		{"shared_consented", service.Group{Platform: "openai", Status: "active", SubscriptionType: "standard"}, "oauth", true, true, true},
		{"shared_composite", service.Group{Platform: "composite", Status: "active", SubscriptionType: "standard"}, "oauth", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, astraGroupTargetAllowed(&tc.group, tc.kind, tc.shared, tc.consent))
		})
	}
}
func astraInt64(v int64) *int64 { return &v }

func TestAstraGroupsRejectQualityAdmissionOwnership(t *testing.T) {
	tx, mock := astraGroupTx(t)
	mock.ExpectQuery("SELECT EXISTS").WithArgs(int64(7), pq.Array([]int64{11})).
		WillReturnRows(sqlmock.NewRows([]string{"protected"}).AddRow(true))
	require.ErrorContains(t, validateAstraGroupOwnership(context.Background(), tx, 7, nil, []int64{11}), "astra_group_ownership_protected")
	mock.ExpectRollback()
	require.NoError(t, tx.Rollback())
}

func TestAstraGroupsSharedStateIsCheckedUnderLock(t *testing.T) {
	for _, tc := range []struct {
		name                                string
		enabled, disabled, exclusive, owner bool
	}{
		{"paused", false, false, false, true}, {"admin_disabled", true, true, false, true},
		{"exclusive", true, false, true, true}, {"owner_disabled", true, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx, mock := astraGroupTx(t)
			mock.ExpectQuery("SELECT a.type").WithArgs(int64(7)).
				WillReturnRows(sqlmock.NewRows([]string{"type", "shared", "consent", "privacy"}).AddRow("oauth", true, true, true))
			mock.ExpectQuery("(?s)SELECT s.enabled.*FOR UPDATE OF s FOR SHARE OF u").WithArgs(int64(7)).
				WillReturnRows(sqlmock.NewRows([]string{"enabled", "disabled", "exclusive", "owner"}).AddRow(tc.enabled, tc.disabled, tc.exclusive, tc.owner))
			require.ErrorContains(t, validateAstraGroupTargets(context.Background(), tx, 7, &astraActionState{}), "astra_group_ownership_protected")
			mock.ExpectRollback()
			require.NoError(t, tx.Rollback())
		})
	}
}

func TestAstraGroupsMissingOrRestrictedTargetStopsBeforeWrites(t *testing.T) {
	for _, tc := range []struct {
		name             string
		present, privacy bool
	}{{"missing", false, false}, {"privacy", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			tx, mock := astraGroupTx(t)
			mock.ExpectQuery("SELECT a.type").WithArgs(int64(7)).
				WillReturnRows(sqlmock.NewRows([]string{"type", "shared", "consent", "privacy"}).AddRow("oauth", false, false, false))
			rows := sqlmock.NewRows([]string{"id", "platform", "status", "subscription_type", "is_exclusive", "is_shared_pool", "require_oauth_only", "exclusive_owner_user_id", "require_privacy_set"})
			if tc.present {
				rows.AddRow(11, "openai", "active", "standard", false, false, false, nil, tc.privacy)
			}
			mock.ExpectQuery("SELECT id,platform,status,subscription_type").WithArgs(pq.Array([]int64{11})).WillReturnRows(rows)
			state := astraActionState{Mode: "groups", GroupIDs: []int64{11}}
			changed, _, err := reconcileAstraGroups(context.Background(), tx, 7, &state, nil, true, false)
			require.Error(t, err)
			require.False(t, changed)
			mock.ExpectRollback()
			require.NoError(t, tx.Rollback())
		})
	}
}

func TestAstraGroupsInsertCollisionKeepsManualMembership(t *testing.T) {
	tx, mock := astraGroupTx(t)
	state := astraActionState{Mode: "groups", GroupIDs: []int64{11}}
	expectAstraTargets(mock, state.GroupIDs)
	mock.ExpectQuery("INSERT INTO account_groups").WillReturnError(sql.ErrNoRows)
	changed, _, err := reconcileAstraGroups(context.Background(), tx, 7, &state, nil, true, false)
	require.ErrorContains(t, err, "astra_restore_conflict")
	require.False(t, changed)
	mock.ExpectRollback()
	require.NoError(t, tx.Rollback())
}
