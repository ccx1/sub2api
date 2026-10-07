//go:build unit

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func admissionFirstEnableFixture(t *testing.T) (*admissionPGFixture, int64, service.SharedPoolAccountState) {
	t.Helper()
	f := newAdmissionPGFixture(t)
	f.exec(t, `ALTER TABLE accounts ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()`)
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.PrecheckEnabled = true; p.MatchGroupIDs = []int64{3} })
	id := f.account(t)
	f.exec(t, `DELETE FROM account_groups WHERE account_id=$1`, id)
	f.exec(t, `INSERT INTO shared_pool_accounts(account_id,enabled,assigned,admin_disabled) VALUES($1,FALSE,FALSE,TRUE)`, id)
	f.exec(t, `UPDATE accounts SET extra='{"shared_pool_owner_id":1,"shared_pool_enabled":false,"shared_pool_admin_disabled":true,"shared_pool_dispatch_consent":true}' WHERE id=$1`, id)
	a := &service.Account{Platform: "openai", Type: "oauth", GroupIDs: []int64{3}, Credentials: map[string]any{"plan_type": "pro"},
		Extra: map[string]any{service.SharedPoolOwnerKey: int64(1), service.SharedPoolEnabledKey: true, service.SharedPoolAdminDisabledKey: false, service.SharedPoolDispatchConsentKey: true}}
	preparer := &accountRepository{sql: f.db}
	require.NoError(t, preparer.PrepareQualityAdmission(context.Background(), a))
	marker, err := accountAdmissionPrecheck(a)
	require.NoError(t, err)
	require.NotNil(t, marker)
	return f, id, service.SharedPoolAccountState{OwnerID: 0, Enabled: new(true), AdminDisabled: new(false), GroupIDs: &a.GroupIDs, AdmissionPrecheck: marker}
}

func TestAdmissionPrecheckPostgresFirstEnableAtomicity(t *testing.T) {
	for _, failure := range []string{"", "candidate", "outbox"} {
		t.Run("stage_"+failure, func(t *testing.T) {
			f, id, state := admissionFirstEnableFixture(t)
			if failure == "candidate" {
				f.exec(t, `ALTER TABLE quality_admission_candidates ADD CONSTRAINT fixture_reject_candidate CHECK(false) NOT VALID`)
			}
			if failure == "outbox" {
				f.exec(t, `ALTER TABLE scheduler_outbox ADD CONSTRAINT fixture_reject_outbox CHECK(false) NOT VALID`)
			}
			repo := &sharedPoolRepository{db: f.db}
			err := repo.SetSharedAccountState(context.Background(), id, state)
			var enabled, assigned, disabled bool
			require.NoError(t, f.db.QueryRow(`SELECT enabled,assigned,admin_disabled FROM shared_pool_accounts WHERE account_id=$1`, id).Scan(&enabled, &assigned, &disabled))
			var markerPresent bool
			require.NoError(t, f.db.QueryRow(`SELECT extra ? 'quality_admission_precheck' FROM accounts WHERE id=$1`, id).Scan(&markerPresent))
			if failure != "" {
				require.Error(t, err)
				require.False(t, enabled)
				require.False(t, assigned)
				require.True(t, disabled)
				require.False(t, markerPresent)
				require.Empty(t, f.groupIDs(t, id))
				var count int
				require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM quality_admission_candidates`).Scan(&count))
				require.Zero(t, count)
				return
			}
			require.NoError(t, err)
			require.True(t, enabled)
			require.True(t, assigned)
			require.False(t, disabled)
			require.True(t, markerPresent)
			require.Equal(t, []int64{1}, f.groupIDs(t, id))
			candidate := f.candidate(t, id)
			require.Equal(t, "pending", candidate.Status)
			require.True(t, candidate.Membership.Captured)
			require.Equal(t, []int64{3}, admissionBindingIDs(candidate.Membership.Original))
			require.Equal(t, int64(1), candidate.RuleID)
			// 创建后扫描前切源，已有candidate仍可显示冲突，不会无声滞留。
			f.exec(t, `INSERT INTO groups(id) VALUES(4)`)
			f.save(t, func(p *service.QualityAdmissionPolicy) { p.SourceGroupID = 4 })
			claim, err := f.repo.Claim(context.Background())
			require.NoError(t, err)
			require.Nil(t, claim)
			require.Equal(t, "conflict", f.candidate(t, id).Status)
			require.Equal(t, []int64{3}, admissionBindingIDs(f.candidate(t, id).Membership.Original))
		})
	}
}

func TestAdmissionPrecheckPostgresFirstEnableRejectsStaleRule(t *testing.T) {
	for _, change := range []string{"generation", "source", "disabled", "deleted", "match"} {
		t.Run(change, func(t *testing.T) {
			f, id, state := admissionFirstEnableFixture(t)
			switch change {
			case "generation":
				f.save(t, func(p *service.QualityAdmissionPolicy) { p.Prompt = "changed prompt" })
			case "source":
				f.exec(t, `INSERT INTO groups(id) VALUES(4)`)
				f.save(t, func(p *service.QualityAdmissionPolicy) { p.SourceGroupID = 4 })
			case "disabled", "deleted":
				f.save(t, func(p *service.QualityAdmissionPolicy) { p.Enabled = false })
				if change == "deleted" {
					require.NoError(t, f.repo.DeleteRule(context.Background(), f.policy.ID, f.policy.Revision))
				}
			case "match":
				f.save(t, func(p *service.QualityAdmissionPolicy) { p.MatchGroupIDs = []int64{2} })
			}
			err := (&sharedPoolRepository{db: f.db}).SetSharedAccountState(context.Background(), id, state)
			require.ErrorContains(t, err, "QUALITY_ADMISSION_PRECHECK_CHANGED")
			require.Empty(t, f.groupIDs(t, id))
			var enabled bool
			require.NoError(t, f.db.QueryRow(`SELECT enabled FROM shared_pool_accounts WHERE account_id=$1`, id).Scan(&enabled))
			require.False(t, enabled)
		})
	}
}

func TestAdmissionPrecheckPostgresFirstEnablePreservesConcurrentManualAssignment(t *testing.T) {
	f, id, state := admissionFirstEnableFixture(t)
	f.exec(t, `INSERT INTO account_groups(account_id,group_id,priority) VALUES($1,3,19)`, id)
	f.exec(t, `UPDATE shared_pool_accounts SET assigned=TRUE WHERE account_id=$1`, id)
	err := (&sharedPoolRepository{db: f.db}).SetSharedAccountState(context.Background(), id, state)
	require.ErrorContains(t, err, "QUALITY_ADMISSION_PRECHECK_CHANGED")
	require.Equal(t, []int64{3}, f.groupIDs(t, id))
	var priority int
	require.NoError(t, f.db.QueryRow(`SELECT priority FROM account_groups WHERE account_id=$1 AND group_id=3`, id).Scan(&priority))
	require.Equal(t, 19, priority)
}
