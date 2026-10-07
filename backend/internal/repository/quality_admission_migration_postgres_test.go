//go:build unit

package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestQualityAdmissionPostgresLegacyMigrationPreservesOwnedGroups(t *testing.T) {
	for _, mode := range []string{"append", "replace"} {
		t.Run(mode, func(t *testing.T) {
			f := newAdmissionPGDatabase(t)
			id := f.account(t)
			var created time.Time
			var models []byte
			var priority int
			require.NoError(t, f.db.QueryRow(`SELECT priority,allowed_models,created_at FROM account_groups WHERE account_id=$1 AND group_id=1`, id).Scan(&priority, &models, &created))
			original := admissionGroupBinding{GroupID: 1, Priority: priority, AllowedModels: models, CreatedAt: created}
			f.exec(t, `INSERT INTO account_groups(account_id,group_id) VALUES($1,2)`, id)
			require.NoError(t, f.db.QueryRow(`SELECT created_at FROM account_groups WHERE account_id=$1 AND group_id=2`, id).Scan(&created))
			if mode == "replace" {
				f.exec(t, `DELETE FROM account_groups WHERE account_id=$1 AND group_id=1`, id)
			}
			membership, err := json.Marshal(map[string]any{"mode": mode, "target": admissionGroupBinding{GroupID: 2, Priority: 50, CreatedAt: created}, "original": []admissionGroupBinding{original}})
			require.NoError(t, err)
			p := service.DefaultQualityAdmissionPolicy()
			p.Enabled = true
			p.TargetGroupID = 2
			p.ModelID = "gpt-5.5"
			p.Generation = 7
			p.Revision = 4
			p.MembershipMode = mode
			raw, err := json.Marshal(p)
			require.NoError(t, err)
			f.exec(t, `UPDATE quality_admission_policy SET config=$1::jsonb WHERE id=1`, string(raw))
			f.exec(t, `INSERT INTO quality_admission_candidates(account_id,generation,status,membership) VALUES($1,7,'admitted',$2::jsonb)`, id, string(membership))
			before := f.groupIDs(t, id)
			f.migrate(t, "266_quality_admission_rules.sql")
			legacy, err := f.repo.GetPolicy(context.Background())
			require.NoError(t, err)
			require.False(t, legacy.Enabled)
			require.Equal(t, int64(1), legacy.ID)
			require.Zero(t, legacy.SourceGroupID)
			require.Equal(t, before, f.groupIDs(t, id))
			require.Equal(t, int64(1), f.candidate(t, id).RuleID)
			legacy.Enabled = true
			legacy.SourceGroupID = 1
			legacy.FailureMode = "group"
			legacy.FailureGroupID = 3
			f.policy, err = f.repo.SaveRule(context.Background(), legacy)
			require.NoError(t, err)
			require.Equal(t, []int64{1}, f.groupIDs(t, id))
			require.Equal(t, "pending", f.candidate(t, id).Status)
			var gotModels string
			require.NoError(t, f.db.QueryRow(`SELECT priority,allowed_models FROM account_groups WHERE account_id=$1 AND group_id=1`, id).Scan(&priority, &gotModels))
			require.Equal(t, 37, priority)
			require.JSONEq(t, `["gpt-5.5"]`, gotModels)
			f.qualify(t, id)
			require.NoError(t, f.repo.Reconcile(context.Background()))
			require.Equal(t, []int64{2}, f.groupIDs(t, id))
		})
	}
}

func TestQualityAdmissionPostgresPrecheckCriteriaRetainsOriginalSnapshot(t *testing.T) {
	f := newAdmissionPGFixture(t)
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.PrecheckEnabled = true })
	id := f.precheckedAccount(t, false)
	f.qualify(t, id)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, []int64{2, 3}, f.groupIDs(t, id))
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.Prompt = "new criteria" })
	require.Equal(t, []int64{1}, f.groupIDs(t, id))
	require.Equal(t, []int64{3}, admissionBindingIDs(f.candidate(t, id).Membership.Original))
	f.exhaust(t, id, "incorrect")
	require.Equal(t, []int64{3}, f.groupIDs(t, id), "旧marker版本不能覆盖持久化original快照")
}

func TestQualityAdmissionPostgresFailureRoutingRollsBackAndRetries(t *testing.T) {
	f := newAdmissionPGFixture(t)
	f.save(t, func(p *service.QualityAdmissionPolicy) {
		p.PrecheckEnabled = true
		p.MaxAttempts = 2
		p.RequiredPasses = 2
	})
	id := f.precheckedAccount(t, false)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	first := f.claim(t)
	require.NoError(t, f.repo.Complete(context.Background(), first, &service.QualityAdmissionResult{Verdict: "incorrect"}))
	last := f.claim(t)
	f.exec(t, `ALTER TABLE scheduler_outbox ADD CONSTRAINT fixture_fail_failure_route CHECK(false) NOT VALID`)
	require.Error(t, f.repo.Complete(context.Background(), last, &service.QualityAdmissionResult{Verdict: "incorrect"}))
	require.Equal(t, "checking", f.candidate(t, id).Status)
	require.Equal(t, []int64{1}, f.groupIDs(t, id))
	f.exec(t, `ALTER TABLE scheduler_outbox DROP CONSTRAINT fixture_fail_failure_route`)
	require.NoError(t, f.repo.Complete(context.Background(), last, &service.QualityAdmissionResult{Verdict: "incorrect"}))
	require.Equal(t, "failed", f.candidate(t, id).Status)
	require.Equal(t, []int64{3}, f.groupIDs(t, id))
}
