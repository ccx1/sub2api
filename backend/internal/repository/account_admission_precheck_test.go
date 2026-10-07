//go:build unit

package repository

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAdmissionPrecheckKeepsOriginalGroupsAndMatchesRules(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	policy := service.DefaultQualityAdmissionPolicy()
	policy.ID, policy.Generation, policy.Enabled, policy.PrecheckEnabled = 9, 2, true, true
	policy.ModelID = "gpt-6-astra"
	policy.SourceGroupID, policy.MatchGroupIDs = 3, []int64{7}
	raw, _ := json.Marshal(policy)
	mock.ExpectQuery("SELECT id,config FROM quality_admission_rules").WillReturnRows(sqlmock.NewRows([]string{"id", "config"}).AddRow(9, raw))
	mock.ExpectQuery("SELECT id,platform,status,subscription_type,is_exclusive,is_shared_pool,require_oauth_only").WithArgs(int64(3)).WillReturnRows(
		sqlmock.NewRows([]string{"id", "platform", "status", "subscription_type", "is_exclusive", "is_shared_pool", "require_oauth_only"}).AddRow(3, "openai", "active", "standard", false, false, true))
	account := &service.Account{Platform: "openai", Type: "oauth", GroupIDs: []int64{7, 8}, Extra: map[string]any{"existing": true}}
	err = (&accountRepository{sql: db}).PrepareQualityAdmission(context.Background(), account)
	require.NoError(t, err)
	require.Equal(t, []int64{3}, account.GroupIDs)
	marker := account.Extra[service.QualityAdmissionPrecheckExtraKey].(service.QualityAdmissionPrecheck)
	require.Equal(t, []int64{7, 8}, marker.OriginalGroupIDs)
	require.EqualValues(t, 9, marker.RuleID)
	require.True(t, account.Extra["existing"].(bool))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestAdmissionPrecheckPreservesNonMatchingAndUnauthorizedAccounts(t *testing.T) {
	for _, tc := range []struct {
		name   string
		kind   string
		groups []int64
		extra  map[string]any
		query  bool
	}{
		{"api key", "apikey", []int64{7}, nil, false},
		{"sharing paused", "oauth", []int64{7}, map[string]any{service.SharedPoolOwnerKey: 1, service.SharedPoolEnabledKey: false}, false},
		{"unconsented", "oauth", []int64{7}, map[string]any{service.SharedPoolOwnerKey: 1, service.SharedPoolEnabledKey: true}, false},
		{"other normal group", "oauth", []int64{8}, nil, true},
		{"already pending", "oauth", []int64{3}, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			if tc.query {
				p := service.QualityAdmissionPolicy{ID: 9, Enabled: true, PrecheckEnabled: true, SourceGroupID: 3, MatchGroupIDs: []int64{7}, ModelID: "gpt-6-astra"}
				raw, _ := json.Marshal(p)
				mock.ExpectQuery("SELECT id,config FROM quality_admission_rules").WillReturnRows(sqlmock.NewRows([]string{"id", "config"}).AddRow(9, raw))
			}
			a := &service.Account{Platform: "openai", Type: tc.kind, GroupIDs: append([]int64(nil), tc.groups...), Extra: tc.extra}
			require.NoError(t, (&accountRepository{sql: db}).PrepareQualityAdmission(context.Background(), a))
			require.Equal(t, tc.groups, a.GroupIDs)
			require.NotContains(t, a.Extra, service.QualityAdmissionPrecheckExtraKey)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestAdmissionPrecheckDoesNotSilentlyBypassUnavailableConfiguration(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectQuery("SELECT id,config FROM quality_admission_rules").WillReturnError(errors.New("fixture database unavailable"))
	a := &service.Account{Platform: "openai", Type: "oauth", GroupIDs: []int64{7}}
	require.ErrorContains(t, (&accountRepository{sql: db}).PrepareQualityAdmission(context.Background(), a), "fixture database unavailable")
	require.Equal(t, []int64{7}, a.GroupIDs)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestAdmissionPrecheckUnsupportedModelKeepsNormalDestination(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	p := service.QualityAdmissionPolicy{ID: 9, Enabled: true, PrecheckEnabled: true, SourceGroupID: 3, ModelID: "gpt-6-astra"}
	raw, _ := json.Marshal(p)
	mock.ExpectQuery("SELECT id,config FROM quality_admission_rules").WillReturnRows(sqlmock.NewRows([]string{"id", "config"}).AddRow(9, raw))
	a := &service.Account{Platform: "openai", Type: "oauth", GroupIDs: []int64{7},
		Credentials: map[string]any{"model_mapping": map[string]any{"gpt-6-astra": "other"}}}
	require.NoError(t, (&accountRepository{sql: db}).PrepareQualityAdmission(context.Background(), a))
	require.Equal(t, []int64{7}, a.GroupIDs)
	require.NotContains(t, a.Extra, service.QualityAdmissionPrecheckExtraKey)
	require.NoError(t, mock.ExpectationsWereMet())
}
