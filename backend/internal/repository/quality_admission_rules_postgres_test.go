//go:build unit

package repository

import (
	"context"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func (f *admissionPGFixture) secondRule(t *testing.T, change func(*service.QualityAdmissionPolicy)) *service.QualityAdmissionPolicy {
	t.Helper()
	f.exec(t, `INSERT INTO groups(id) VALUES(4),(5),(6) ON CONFLICT DO NOTHING`)
	p := *f.policy
	p.ID, p.Revision, p.SourceGroupID, p.TargetGroupID = 0, 0, 4, 5
	p.Name = "第二条"
	if change != nil {
		change(&p)
	}
	rule, err := f.repo.SaveRule(context.Background(), &p)
	require.NoError(t, err)
	return rule
}

func TestQualityAdmissionPostgresRulesIsolationAndSourceOwnership(t *testing.T) {
	f := newAdmissionPGFixture(t)
	rule := f.secondRule(t, nil)
	a, b := f.account(t), f.account(t)
	f.exec(t, `UPDATE account_groups SET group_id=4 WHERE account_id=$1`, b)
	f.exec(t, `INSERT INTO account_groups(account_id,group_id) VALUES($1,4)`, a)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, int64(1), f.candidate(t, a).RuleID)
	require.Equal(t, rule.ID, f.candidate(t, b).RuleID)
	first := f.claim(t)
	require.Equal(t, a, first.AccountID)
	second := f.claim(t)
	require.Equal(t, b, second.AccountID)
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.Prompt = "新题目" })
	require.NoError(t, f.repo.Complete(context.Background(), first, &service.QualityAdmissionResult{Verdict: "correct"}))
	require.NoError(t, f.repo.Complete(context.Background(), second, &service.QualityAdmissionResult{Verdict: "correct"}))
	require.Zero(t, f.candidate(t, a).ConsecutivePasses)
	require.Equal(t, 1, f.candidate(t, b).ConsecutivePasses)
	snapshot, err := f.repo.RuleSnapshot(context.Background(), rule.ID, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 1, snapshot.Total)
	require.Equal(t, rule.ID, snapshot.Items[0].RuleID)
	f.exec(t, `DELETE FROM account_groups WHERE account_id=$1 AND group_id=1`, a)
	late := f.claim(t)
	require.Equal(t, b, late.AccountID)
	require.Equal(t, "conflict", f.candidate(t, a).Status)
	require.Equal(t, int64(1), f.candidate(t, a).RuleID, "不会被另一个匹配待选组规则抢走")
}

func TestQualityAdmissionPostgresLateResultAfterSourceChange(t *testing.T) {
	for _, change := range []string{"manual", "policy"} {
		t.Run(change, func(t *testing.T) {
			f := newAdmissionPGFixture(t)
			id := f.account(t)
			require.NoError(t, f.repo.Reconcile(context.Background()))
			claim := f.claim(t)
			if change == "manual" {
				f.exec(t, `UPDATE account_groups SET group_id=3 WHERE account_id=$1`, id)
			} else {
				f.save(t, func(p *service.QualityAdmissionPolicy) { p.SourceGroupID = 3 })
			}
			before := f.groupIDs(t, id)
			require.NoError(t, f.repo.Complete(context.Background(), claim, &service.QualityAdmissionResult{Verdict: "correct"}))
			require.Equal(t, before, f.groupIDs(t, id))
			require.Zero(t, f.candidate(t, id).ConsecutivePasses)
		})
	}
}

func TestQualityAdmissionPostgresRuleConflictAndSharedTargetCapacity(t *testing.T) {
	f := newAdmissionPGFixture(t)
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.MaxMembers = 1 })
	rule := f.secondRule(t, func(p *service.QualityAdmissionPolicy) { p.TargetGroupID = 2; p.ModelID = "gpt-5.4" })
	conflict := *rule
	conflict.SourceGroupID = 1
	_, err := f.repo.SaveRule(context.Background(), &conflict)
	require.ErrorContains(t, err, "QUALITY_ADMISSION_SOURCE_CONFLICT")
	conflict = *rule
	conflict.MaxMembers = 2
	_, err = f.repo.SaveRule(context.Background(), &conflict)
	require.ErrorContains(t, err, "QUALITY_ADMISSION_CAPACITY_CONFLICT")
	a, b := f.account(t), f.account(t)
	f.exec(t, `UPDATE account_groups SET group_id=4 WHERE account_id=$1`, b)
	for _, entry := range []struct{ id, rule, generation int64 }{{a, 1, f.policy.Generation}, {b, rule.ID, rule.Generation}} {
		f.exec(t, `INSERT INTO quality_admission_candidates(account_id,rule_id,generation,status,consecutive_passes,qualified_at)
			VALUES($1,$2,$3,'standby',2,NOW())`, entry.id, entry.rule, entry.generation)
	}
	var wg sync.WaitGroup
	results := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() { defer wg.Done(); results <- f.repo.Reconcile(context.Background()) }()
	}
	wg.Wait()
	close(results)
	for err := range results {
		require.NoError(t, err)
	}
	require.Equal(t, "admitted", f.candidate(t, a).Status)
	require.Equal(t, "standby", f.candidate(t, b).Status)
	var count int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM account_groups WHERE group_id=2`).Scan(&count))
	require.Equal(t, 1, count)
}

func TestQualityAdmissionPostgresDeleteRulesKeepsAudit(t *testing.T) {
	f := newAdmissionPGFixture(t)
	rule := f.secondRule(t, nil)
	require.ErrorContains(t, f.repo.DeleteRule(context.Background(), rule.ID, rule.Revision), "QUALITY_ADMISSION_DELETE_ACTIVE")
	rule.Enabled = false
	rule, err := f.repo.SaveRule(context.Background(), rule)
	require.NoError(t, err)
	require.ErrorContains(t, f.repo.DeleteRule(context.Background(), rule.ID, rule.Revision-1), "QUALITY_ADMISSION_REVISION")
	id := f.account(t)
	f.exec(t, `INSERT INTO quality_admission_candidates(account_id,rule_id,generation,status) VALUES($1,$2,$3,'failed')`, id, rule.ID, rule.Generation)
	require.NoError(t, f.repo.DeleteRule(context.Background(), rule.ID, rule.Revision))
	_, err = f.repo.GetRule(context.Background(), rule.ID)
	require.ErrorContains(t, err, "QUALITY_ADMISSION_NOT_FOUND")
	require.Equal(t, rule.ID, f.candidate(t, id).RuleID)
	rules, err := f.repo.ListRules(context.Background())
	require.NoError(t, err)
	require.Len(t, rules, 1)
}
