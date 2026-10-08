//go:build unit

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAstraExclusiveDonorPostgresDynamicGroupsRequireCurrentQualification(t *testing.T) {
	f := newAdmissionPGFixture(t)
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.ContinuousCheckEnabled = true })
	id := f.exclusiveAccount(t, true)
	ids, err := astraGroupAccountIDs(t.Context(), f.db, []int64{1, 9}, true)
	require.NoError(t, err)
	require.Empty(t, ids, "私有/待选关系不授予借票资格")
	f.qualify(t, id)
	require.NoError(t, f.repo.Reconcile(t.Context()))
	ids, err = astraGroupAccountIDs(t.Context(), f.db, []int64{2, 9}, true)
	require.NoError(t, err)
	require.Equal(t, []int64{id}, ids, "双组成员去重且不依赖Cookie")
	f.exec(t, `UPDATE quality_admission_candidates SET next_check_at=NOW() WHERE account_id=$1`, id)
	claim, err := f.repo.Claim(t.Context())
	require.NoError(t, err)
	require.NotNil(t, claim)
	ids, err = astraGroupAccountIDs(t.Context(), f.db, []int64{2}, true)
	require.NoError(t, err)
	require.Equal(t, []int64{id}, ids, "有效入选在持续检测期间仍有资格")
	require.NoError(t, f.repo.Complete(t.Context(), claim, &service.QualityAdmissionResult{Verdict: "incorrect"}))
	ids, err = astraGroupAccountIDs(t.Context(), f.db, []int64{1, 9}, true)
	require.NoError(t, err)
	require.Empty(t, ids)
	f.assertExclusiveSelfAvailable(t, id)
}

func TestAstraExclusiveDonorPostgresCannotBorrowStaleOrManualMembership(t *testing.T) {
	for _, change := range []string{"revoked", "expired", "owner", "rule disabled", "generation", "preferred disabled", "manually admitted", "identity", "stale extra"} {
		t.Run(change, func(t *testing.T) {
			f := newAdmissionPGFixture(t)
			id := f.exclusiveAccount(t, true)
			f.qualify(t, id)
			require.NoError(t, f.repo.Reconcile(t.Context()))
			switch change {
			case "revoked":
				f.exec(t, `UPDATE exclusive_account_grants SET revoked_at=NOW() WHERE account_id=$1`, id)
			case "expired":
				f.exec(t, `UPDATE exclusive_account_grants SET expires_at=NOW()-INTERVAL '1 second' WHERE account_id=$1`, id)
			case "owner":
				f.exec(t, `UPDATE users SET status='disabled' WHERE id=1`)
			case "rule disabled":
				f.exec(t, `UPDATE quality_admission_rules SET config=config||'{"enabled":false}' WHERE id=1`)
			case "generation":
				f.exec(t, `UPDATE quality_admission_candidates SET generation=generation+1 WHERE account_id=$1`, id)
			case "preferred disabled":
				f.exec(t, `UPDATE groups SET status='disabled' WHERE id=2`)
			case "manually admitted":
				f.exec(t, `UPDATE quality_admission_candidates SET status='checking',admitted_at=NULL,membership='{}' WHERE account_id=$1`, id)
			case "identity":
				f.exec(t, `UPDATE shared_pool_accounts SET upstream_identity='changed' WHERE account_id=$1`, id)
			case "stale extra":
				f.exec(t, `UPDATE accounts SET extra=extra||'{"exclusive_mode":false}' WHERE id=$1`, id)
				f.exec(t, `UPDATE exclusive_account_grants SET revoked_at=NOW() WHERE account_id=$1`, id)
			}
			ids, err := astraGroupAccountIDs(t.Context(), f.db, []int64{9}, true)
			require.NoError(t, err)
			require.Empty(t, ids)
		})
	}
}
