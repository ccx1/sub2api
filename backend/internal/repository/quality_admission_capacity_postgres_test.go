//go:build unit

package repository

import (
	"context"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestQualityAdmissionPostgresConcurrentCapacityAndFIFO(t *testing.T) {
	f := newAdmissionPGFixture(t)
	manual := f.account(t)
	f.exec(t, `UPDATE accounts SET created_at=NOW()-INTERVAL '1 day' WHERE id=$1`, manual)
	f.exec(t, `INSERT INTO account_groups(account_id,group_id) VALUES($1,2)`, manual)
	f.exec(t, `DELETE FROM account_groups WHERE account_id=$1 AND group_id=1`, manual)
	ids := make([]int64, 8)
	for i := range ids {
		ids[i] = f.account(t)
		f.exec(t, `INSERT INTO quality_admission_candidates(account_id,generation,status,consecutive_passes,qualified_at)
			VALUES($1,$2,'standby',2,NOW()+$3*INTERVAL '1 millisecond')`, ids[i], f.policy.Generation, i)
	}
	var wg sync.WaitGroup
	errors := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); errors <- f.repo.Reconcile(context.Background()) }()
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		require.NoError(t, err)
	}
	require.Equal(t, "admitted", f.candidate(t, ids[0]).Status)
	for _, id := range ids[1:] {
		require.Equal(t, "standby", f.candidate(t, id).Status)
	}
	var count int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM account_groups WHERE group_id=2`).Scan(&count))
	require.Equal(t, 2, count)
	f.exec(t, `UPDATE accounts SET status='disabled' WHERE id=$1`, ids[0])
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, "admitted", f.candidate(t, ids[1]).Status)
	f.exec(t, `UPDATE accounts SET status='active' WHERE id=$1`, ids[0])
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, []int64{1}, f.groupIDs(t, ids[0]))
	require.Equal(t, []int64{2}, f.groupIDs(t, manual))
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.MaxMembers = 1 })
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, "standby", f.candidate(t, ids[1]).Status)
	require.Equal(t, []int64{2}, f.groupIDs(t, manual))
	snapshot, err := f.repo.Snapshot(context.Background(), 1, 2)
	require.NoError(t, err)
	require.Equal(t, 1, snapshot.Summary.Members)
	require.Zero(t, snapshot.Summary.ManagedMembers)
	require.Equal(t, 8, snapshot.Total)
	require.Len(t, snapshot.Items, 2)
}

func TestQualityAdmissionPostgresUnavailableMembersDoNotConsumeCapacity(t *testing.T) {
	f := newAdmissionPGFixture(t)
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.MaxMembers = 2 })
	first := f.account(t)
	second := f.account(t)
	f.qualify(t, first)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	f.qualify(t, second)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	third := f.account(t)
	f.qualify(t, third)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, "standby", f.candidate(t, third).Status)
	f.exec(t, `UPDATE accounts SET schedulable=FALSE WHERE id=$1`, first)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, "admitted", f.candidate(t, second).Status)
	require.Equal(t, "admitted", f.candidate(t, third).Status)
	fourth := f.account(t)
	f.exec(t, `INSERT INTO shared_pool_accounts(account_id,enabled,admin_disabled) VALUES($1,TRUE,FALSE)`, fourth)
	f.exec(t, `UPDATE accounts SET extra='{"shared_pool_owner_id":1,"shared_pool_enabled":true,"shared_pool_dispatch_consent":true}' WHERE id=$1`, fourth)
	f.qualify(t, fourth)
	f.exec(t, `INSERT INTO shared_pool_accounts(account_id,enabled) VALUES($1,TRUE)`, second)
	f.exec(t, `UPDATE accounts SET extra='{"shared_pool_owner_id":1,"shared_pool_enabled":true,"shared_pool_dispatch_consent":true}' WHERE id=$1`, second)
	f.exec(t, `UPDATE shared_pool_accounts SET enabled=FALSE WHERE account_id=$1`, second)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, "admitted", f.candidate(t, fourth).Status)
	var count int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM account_groups WHERE group_id=2`).Scan(&count))
	require.Equal(t, 2, count, "仅可用成员占用容量")
}

func TestQualityAdmissionPostgresConcurrentClaimHasSingleLease(t *testing.T) {
	f := newAdmissionPGFixture(t)
	id := f.account(t)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	var wg sync.WaitGroup
	type outcome struct {
		claim *service.QualityAdmissionClaim
		err   error
	}
	results := make(chan outcome, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			claim, err := f.repo.Claim(context.Background())
			results <- outcome{claim, err}
		}()
	}
	wg.Wait()
	close(results)
	claims := 0
	for result := range results {
		require.NoError(t, result.err)
		if result.claim != nil {
			claims++
		}
	}
	require.Equal(t, 1, claims)
	require.Equal(t, 1, f.candidate(t, id).Attempts)
}

func TestQualityAdmissionPostgresStandbyExpiryAndLowerCapacity(t *testing.T) {
	f := newAdmissionPGFixture(t)
	first := f.account(t)
	f.qualify(t, first)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	second := f.account(t)
	f.qualify(t, second)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.MaxMembers = 1 })
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, "admitted", f.candidate(t, first).Status)
	require.Equal(t, "standby", f.candidate(t, second).Status)
	f.exec(t, `UPDATE quality_admission_candidates SET qualified_at=NOW()-INTERVAL '2 days' WHERE account_id=$1`, second)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, "pending", f.candidate(t, second).Status)
	require.Zero(t, f.candidate(t, second).ConsecutivePasses)
}

func TestQualityAdmissionPostgresRollbackAndRestoreGroupValidation(t *testing.T) {
	f := newAdmissionPGFixture(t)
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.MembershipMode = "replace" })
	id := f.account(t)
	f.qualify(t, id)
	f.exec(t, `ALTER TABLE scheduler_outbox ADD CONSTRAINT fixture_reject CHECK(false) NOT VALID`)
	require.Error(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, "standby", f.candidate(t, id).Status)
	require.Equal(t, []int64{1}, f.groupIDs(t, id))
	f.exec(t, `ALTER TABLE scheduler_outbox DROP CONSTRAINT fixture_reject`)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	f.exec(t, `UPDATE groups SET status='disabled' WHERE id=1`)
	next := *f.policy
	next.TargetGroupID = 3
	_, err := f.repo.SavePolicy(context.Background(), &next)
	require.ErrorContains(t, err, "QUALITY_ADMISSION_GROUP")
	current, err := f.repo.GetPolicy(context.Background())
	require.NoError(t, err)
	require.Equal(t, f.policy.Revision, current.Revision)
	require.Equal(t, []int64{2}, f.groupIDs(t, id))
	require.Equal(t, "admitted", f.candidate(t, id).Status)
	f.exec(t, `UPDATE accounts SET status='disabled' WHERE id=$1`, id)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, "conflict", f.candidate(t, id).Status)
	require.Equal(t, []int64{2}, f.groupIDs(t, id))
	other := f.account(t)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	claim := f.claim(t)
	require.Equal(t, other, claim.AccountID, "单个账号的恢复冲突不能阻断其他账号检测")
}

func TestQualityAdmissionPostgresCandidateWriteFailureRollsBackOutbox(t *testing.T) {
	f := newAdmissionPGFixture(t)
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.MembershipMode = "replace" })
	id := f.account(t)
	f.qualify(t, id)
	f.exec(t, `ALTER TABLE quality_admission_candidates ADD CONSTRAINT fixture_reject_admit CHECK(status<>'admitted') NOT VALID`)
	require.Error(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, "standby", f.candidate(t, id).Status)
	require.Equal(t, []int64{1}, f.groupIDs(t, id))
	var count int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM scheduler_outbox`).Scan(&count))
	require.Zero(t, count, "候选状态失败时，同事务outbox及关系均回滚")
}

func TestQualityAdmissionPostgresSharedConsentAndLateDiscovery(t *testing.T) {
	f := newAdmissionPGFixture(t)
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.MembershipMode = "replace" })
	f.exec(t, `UPDATE groups SET is_exclusive=TRUE WHERE id=2`)
	id := f.account(t)
	f.exec(t, `INSERT INTO shared_pool_accounts(account_id,enabled) VALUES($1,FALSE)`, id)
	f.exec(t, `UPDATE accounts SET extra='{"shared_pool_owner_id":1,"shared_pool_enabled":false,"shared_pool_dispatch_consent":false}' WHERE id=$1`, id)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	var count int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM quality_admission_candidates`).Scan(&count))
	require.Zero(t, count)
	f.exec(t, `UPDATE shared_pool_accounts SET enabled=TRUE WHERE account_id=$1`, id)
	f.exec(t, `UPDATE accounts SET extra=extra||'{"shared_pool_dispatch_consent":true,"shared_pool_enabled":true}' WHERE id=$1`, id)
	f.qualify(t, id)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, []int64{2}, f.groupIDs(t, id))
	f.exec(t, `UPDATE shared_pool_accounts SET enabled=FALSE WHERE account_id=$1`, id)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, []int64{1}, f.groupIDs(t, id))
	var enabled, assigned bool
	require.NoError(t, f.db.QueryRow(`SELECT enabled,assigned FROM shared_pool_accounts WHERE account_id=$1`, id).Scan(&enabled, &assigned))
	require.False(t, enabled)
	require.True(t, assigned)
	require.Equal(t, "ineligible", f.candidate(t, id).Status)
}

func TestQualityAdmissionPostgresSharedConsentChangeFencesResult(t *testing.T) {
	f := newAdmissionPGFixture(t)
	id := f.account(t)
	f.exec(t, `INSERT INTO shared_pool_accounts(account_id) VALUES($1)`, id)
	f.exec(t, `UPDATE accounts SET extra='{"shared_pool_owner_id":1,"shared_pool_enabled":true,"shared_pool_dispatch_consent":true}' WHERE id=$1`, id)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	claim := f.claim(t)
	f.exec(t, `UPDATE accounts SET extra=extra||'{"shared_pool_dispatch_consent":false}' WHERE id=$1`, id)
	require.NoError(t, f.repo.Complete(context.Background(), claim, &service.QualityAdmissionResult{Verdict: "correct"}))
	require.Equal(t, "ineligible", f.candidate(t, id).Status)
	require.Zero(t, f.candidate(t, id).ConsecutivePasses)
	require.Equal(t, []int64{1}, f.groupIDs(t, id))
}

func TestQualityAdmissionPostgresAssignedFlagNeverDowngrades(t *testing.T) {
	f := newAdmissionPGFixture(t)
	id := f.account(t)
	f.exec(t, `DELETE FROM account_groups WHERE account_id=$1`, id)
	f.exec(t, `INSERT INTO shared_pool_accounts(account_id,assigned) VALUES($1,TRUE)`, id)
	f.exec(t, `UPDATE shared_pool_accounts SET assigned=TRUE WHERE account_id=$1`, id)
	f.exec(t, `INSERT INTO quality_admission_candidates(account_id,generation,status,consecutive_passes,qualified_at)
		VALUES($1,$2,'standby',2,NOW())`, id, f.policy.Generation)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	var assigned bool
	require.NoError(t, f.db.QueryRow(`SELECT assigned FROM shared_pool_accounts WHERE account_id=$1`, id).Scan(&assigned))
	require.True(t, assigned, "原有assigned=true即使关系为空也不能被自动规则降级")
}
