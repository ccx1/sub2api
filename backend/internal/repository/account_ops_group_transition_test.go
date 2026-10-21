package repository

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAccountOpsAdoptionUsesMatchingCredentialAndRule(t *testing.T) {
	for _, matched := range []bool{true, false} {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer db.Close()
		mock.ExpectBegin()
		tx, err := db.Begin()
		require.NoError(t, err)
		e := service.AccountOpsEvent{AccountID: 8, Kind: "balance_threshold", Identity: "manual-team", Criteria: "group-rule", LegacyIdentity: "credential-fingerprint", LegacyCriteria: "account-rule", GroupName: "team"}
		rows := sqlmock.NewRows([]string{"episode_id"})
		if matched {
			rows.AddRow("ongoing-episode")
		}
		mock.ExpectQuery("SELECT episode_id").WithArgs("account:8", "balance_threshold", "credential-fingerprint", "account-rule").WillReturnRows(rows)
		if matched {
			mock.ExpectExec("UPDATE account_ops_threshold_monitors target").WithArgs("manual-team", "account:8", e.Kind).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("UPDATE account_ops_threshold_events").WithArgs("manual-team", "team", "manual-team", "group-rule", "account:8", e.Kind, "ongoing-episode").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("UPDATE account_ops_threshold_monitors SET eligible=FALSE").WithArgs("account:8", e.Kind).WillReturnResult(sqlmock.NewResult(0, 1))
		}
		require.NoError(t, adoptAccountOpsLegacyEpisode(context.Background(), tx, e, "manual-team"))
		mock.ExpectRollback()
		require.NoError(t, tx.Rollback())
		require.NoError(t, mock.ExpectationsWereMet())
	}
}
