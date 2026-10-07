//go:build unit

package repository

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

var admissionSchemaSequence atomic.Int64

func init() { admissionSchemaSequence.Store(time.Now().UnixNano()) }

func TestQualityAdmissionPostgresLeaseAndConsecutiveResults(t *testing.T) {
	f := newAdmissionPGFixture(t)
	id := f.account(t)
	f.exec(t, `INSERT INTO account_groups(account_id,group_id) VALUES($1,3)`, id)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	first := f.claim(t)
	correct := &service.QualityAdmissionResult{Verdict: "correct", Reason: "matches"}
	require.NoError(t, f.repo.Complete(context.Background(), first, correct))
	require.NoError(t, f.repo.Complete(context.Background(), first, correct))
	require.Equal(t, 1, f.candidate(t, id).ConsecutivePasses)
	unknown := f.claim(t)
	require.NoError(t, f.repo.Complete(context.Background(), unknown, &service.QualityAdmissionResult{Verdict: "unknown", Reason: "timeout"}))
	require.Equal(t, 1, f.candidate(t, id).ConsecutivePasses)
	wrong := f.claim(t)
	require.NoError(t, f.repo.Complete(context.Background(), wrong, &service.QualityAdmissionResult{Verdict: "incorrect"}))
	require.Zero(t, f.candidate(t, id).ConsecutivePasses)
	stale := f.claim(t)
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.MaxMembers = 3 })
	require.NoError(t, f.repo.Complete(context.Background(), stale, correct))
	require.Zero(t, f.candidate(t, id).ConsecutivePasses)
	last := f.claim(t)
	require.NoError(t, f.repo.Complete(context.Background(), last, &service.QualityAdmissionResult{Verdict: "unknown"}))
	require.Equal(t, "failed", f.candidate(t, id).Status)
	require.Equal(t, 5, f.candidate(t, id).Attempts)
	require.Equal(t, []int64{3}, f.groupIDs(t, id))
}

func TestQualityAdmissionPostgresExpiredLeaseCannotAdvance(t *testing.T) {
	f := newAdmissionPGFixture(t)
	id := f.account(t)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	old := f.claim(t)
	f.exec(t, `UPDATE quality_admission_candidates SET lease_until=NOW()-INTERVAL '1 second' WHERE account_id=$1`, id)
	require.NoError(t, f.repo.Complete(context.Background(), old, &service.QualityAdmissionResult{Verdict: "correct"}))
	require.Zero(t, f.candidate(t, id).ConsecutivePasses)
	current := f.claim(t)
	require.NotEqual(t, old.Lease, current.Lease)
	require.NoError(t, f.repo.Complete(context.Background(), old, &service.QualityAdmissionResult{Verdict: "correct"}))
	require.NoError(t, f.repo.Complete(context.Background(), current, &service.QualityAdmissionResult{Verdict: "correct"}))
	require.Equal(t, 1, f.candidate(t, id).ConsecutivePasses)
	require.Equal(t, 2, f.candidate(t, id).Attempts)
}

func TestQualityAdmissionPostgresAppendReplaceRestore(t *testing.T) {
	for _, mode := range []string{"append", "replace"} {
		t.Run(mode, func(t *testing.T) {
			f := newAdmissionPGFixture(t)
			f.save(t, func(p *service.QualityAdmissionPolicy) { p.MembershipMode = mode })
			id := f.account(t)
			f.qualify(t, id)
			require.NoError(t, f.repo.Reconcile(context.Background()))
			require.Equal(t, "admitted", f.candidate(t, id).Status)
			want := []int64{2}
			require.Equal(t, want, f.groupIDs(t, id))
			f.exec(t, `UPDATE accounts SET status='disabled' WHERE id=$1`, id)
			require.NoError(t, f.repo.Reconcile(context.Background()))
			require.Equal(t, "ineligible", f.candidate(t, id).Status)
			require.Equal(t, []int64{1}, f.groupIDs(t, id))
			var priority int
			var models string
			var created time.Time
			require.NoError(t, f.db.QueryRow(`SELECT priority,allowed_models,created_at FROM account_groups WHERE account_id=$1 AND group_id=1`, id).Scan(&priority, &models, &created))
			require.Equal(t, 37, priority)
			require.JSONEq(t, `["gpt-5.5"]`, models)
			require.Equal(t, 2026, created.Year())
			require.Equal(t, time.January, created.Month())
		})
	}
}

func TestQualityAdmissionPostgresManualMembershipConflict(t *testing.T) {
	for _, mode := range []string{"append", "replace"} {
		t.Run(mode, func(t *testing.T) {
			f := newAdmissionPGFixture(t)
			f.save(t, func(p *service.QualityAdmissionPolicy) { p.MembershipMode = mode })
			id := f.account(t)
			f.qualify(t, id)
			require.NoError(t, f.repo.Reconcile(context.Background()))
			f.exec(t, `DELETE FROM account_groups WHERE account_id=$1 AND group_id=2`, id)
			f.exec(t, `INSERT INTO account_groups(account_id,group_id,priority) VALUES($1,2,99)`, id)
			f.exec(t, `UPDATE accounts SET status='disabled' WHERE id=$1`, id)
			require.NoError(t, f.repo.Reconcile(context.Background()))
			require.Equal(t, "conflict", f.candidate(t, id).Status)
			var priority int
			require.NoError(t, f.db.QueryRow(`SELECT priority FROM account_groups WHERE account_id=$1 AND group_id=2`, id).Scan(&priority))
			require.Equal(t, 99, priority)
			f.exec(t, `UPDATE accounts SET status='active' WHERE id=$1`, id)
			require.NoError(t, f.repo.Reconcile(context.Background()))
			require.Equal(t, "conflict", f.candidate(t, id).Status)
		})
	}
}

func TestQualityAdmissionPostgresPolicyDisableAndReset(t *testing.T) {
	f := newAdmissionPGFixture(t)
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.MembershipMode = "replace" })
	id := f.account(t)
	f.qualify(t, id)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	previousGeneration := f.policy.Generation
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.Enabled = false })
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, []int64{2}, f.groupIDs(t, id))
	claim, err := f.repo.Claim(context.Background())
	require.NoError(t, err)
	require.Nil(t, claim)
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.Enabled = true; p.TargetGroupID = 3 })
	require.Greater(t, f.policy.Generation, previousGeneration)
	require.Equal(t, []int64{1}, f.groupIDs(t, id))
	require.Equal(t, "pending", f.candidate(t, id).Status)
	require.Zero(t, f.candidate(t, id).Attempts)
	stale := *f.policy
	stale.Revision--
	_, err = f.repo.SavePolicy(context.Background(), &stale)
	require.ErrorContains(t, err, "QUALITY_ADMISSION_REVISION")
}

func TestQualityAdmissionPostgresContinuousCheckKeepsAdmittedOnPassOrUnknown(t *testing.T) {
	f := newAdmissionPGFixture(t)
	f.save(t, func(p *service.QualityAdmissionPolicy) {
		p.ContinuousCheckEnabled = true
		p.ContinuousCheckIntervalSeconds = 60
	})
	id := f.account(t)
	f.qualify(t, id)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, "admitted", f.candidate(t, id).Status)
	require.Equal(t, []int64{2}, f.groupIDs(t, id))

	for _, verdict := range []string{"correct", "unknown"} {
		t.Run(verdict, func(t *testing.T) {
			f.exec(t, `UPDATE quality_admission_candidates SET next_check_at=NOW() WHERE account_id=$1`, id)
			claim := f.claim(t)
			require.NoError(t, f.repo.Complete(context.Background(), claim, &service.QualityAdmissionResult{Verdict: verdict, Reason: verdict}))
			candidate := f.candidate(t, id)
			require.Equal(t, "admitted", candidate.Status)
			require.NotNil(t, candidate.NextCheckAt)
			require.Equal(t, []int64{2}, f.groupIDs(t, id))
		})
	}
}

func TestQualityAdmissionPostgresContinuousIncorrectReturnsToSource(t *testing.T) {
	f := newAdmissionPGFixture(t)
	f.save(t, func(p *service.QualityAdmissionPolicy) {
		p.ContinuousCheckEnabled = true
		p.ContinuousCheckIntervalSeconds = 60
		p.MembershipMode = "replace"
	})
	id := f.account(t)
	f.qualify(t, id)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, []int64{2}, f.groupIDs(t, id))
	f.exec(t, `UPDATE quality_admission_candidates SET next_check_at=NOW() WHERE account_id=$1`, id)
	claim := f.claim(t)
	require.NoError(t, f.repo.Complete(context.Background(), claim, &service.QualityAdmissionResult{Verdict: "incorrect", Reason: "regressed"}))
	candidate := f.candidate(t, id)
	require.Equal(t, "pending", candidate.Status)
	require.Zero(t, candidate.ConsecutivePasses)
	require.Zero(t, candidate.Membership.ContinuousAttempts)
	require.Equal(t, []int64{1}, f.groupIDs(t, id))
}

func TestQualityAdmissionPostgresContinuousDisabledDoesNotClaimAdmitted(t *testing.T) {
	f := newAdmissionPGFixture(t)
	id := f.account(t)
	f.qualify(t, id)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, "admitted", f.candidate(t, id).Status)
	f.exec(t, `UPDATE quality_admission_candidates SET next_check_at=NOW() WHERE account_id=$1`, id)
	claim, err := f.repo.Claim(context.Background())
	require.NoError(t, err)
	require.Nil(t, claim)
}
