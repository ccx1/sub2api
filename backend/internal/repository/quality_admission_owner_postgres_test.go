//go:build unit

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func (f *admissionPGFixture) sharedAccount(t *testing.T) int64 {
	t.Helper()
	id := f.account(t)
	f.exec(t, `INSERT INTO shared_pool_accounts(account_id) VALUES($1)`, id)
	f.exec(t, `UPDATE accounts SET extra='{"shared_pool_owner_id":1,"shared_pool_enabled":true,"shared_pool_dispatch_consent":true}' WHERE id=$1`, id)
	return id
}

func TestQualityAdmissionPostgresOwnerEligibilityDiscovery(t *testing.T) {
	for _, state := range []string{"disabled", "deleted", "missing"} {
		t.Run(state, func(t *testing.T) {
			f := newAdmissionPGFixture(t)
			id := f.sharedAccount(t)
			f.invalidateOwner(t, state)
			require.NoError(t, f.repo.Reconcile(context.Background()))
			snapshot, err := f.repo.Snapshot(context.Background(), 1, 20)
			require.NoError(t, err)
			require.Zero(t, snapshot.Total, "停用、删除或不存在的所有者不可被自动发现")
			f.exec(t, `INSERT INTO users(id,status,deleted_at) VALUES(1,'active',NULL)
				ON CONFLICT(id) DO UPDATE SET status='active',deleted_at=NULL`)
			require.NoError(t, f.repo.Reconcile(context.Background()))
			require.Equal(t, "pending", f.candidate(t, id).Status, "所有者恢复后仍可被发现")
		})
	}
}

func TestQualityAdmissionPostgresOwnerChangeFencesLifecycle(t *testing.T) {
	for _, state := range []string{"disabled", "deleted"} {
		for _, stage := range []string{"claim", "complete", "standby", "admitted"} {
			t.Run(state+"/"+stage, func(t *testing.T) {
				f := newAdmissionPGFixture(t)
				id := f.sharedAccount(t)
				require.NoError(t, f.repo.Reconcile(context.Background()))
				var claim *service.QualityAdmissionClaim
				if stage == "complete" {
					claim = f.claim(t)
				}
				if stage == "standby" || stage == "admitted" {
					f.qualify(t, id)
				}
				if stage == "admitted" {
					require.NoError(t, f.repo.Reconcile(context.Background()))
				}
				f.invalidateOwner(t, state)
				switch stage {
				case "claim":
					actual, err := f.repo.Claim(context.Background())
					require.NoError(t, err)
					require.Nil(t, actual)
				case "complete":
					require.NoError(t, f.repo.Complete(context.Background(), claim, &service.QualityAdmissionResult{Verdict: "correct"}))
				default:
					require.NoError(t, f.repo.Reconcile(context.Background()))
				}
				require.Equal(t, "ineligible", f.candidate(t, id).Status)
				require.Zero(t, f.candidate(t, id).ConsecutivePasses)
				require.Equal(t, []int64{1}, f.groupIDs(t, id))
			})
		}
	}
}

func TestQualityAdmissionPostgresUnavailableOwnerDoesNotConsumeCapacity(t *testing.T) {
	for _, state := range []string{"disabled", "deleted", "missing"} {
		t.Run(state, func(t *testing.T) {
			f := newAdmissionPGFixture(t)
			f.save(t, func(p *service.QualityAdmissionPolicy) { p.MaxMembers = 1 })
			manual := f.sharedAccount(t)
			f.exec(t, `UPDATE accounts SET created_at=NOW()-INTERVAL '1 day' WHERE id=$1`, manual)
			f.exec(t, `INSERT INTO account_groups(account_id,group_id) VALUES($1,2)`, manual)
			f.exec(t, `DELETE FROM account_groups WHERE account_id=$1 AND group_id=1`, manual)
			candidate := f.account(t)
			f.qualify(t, candidate)
			require.NoError(t, f.repo.Reconcile(context.Background()))
			require.Equal(t, "standby", f.candidate(t, candidate).Status)
			f.invalidateOwner(t, state)
			require.NoError(t, f.repo.Reconcile(context.Background()))
			require.Equal(t, "admitted", f.candidate(t, candidate).Status)
			require.Equal(t, []int64{2}, f.groupIDs(t, manual), "不可删除人工关系")
			snapshot, err := f.repo.Snapshot(context.Background(), 1, 20)
			require.NoError(t, err)
			require.Equal(t, 1, snapshot.Summary.Members)
		})
	}
}

func (f *admissionPGFixture) invalidateOwner(t *testing.T, state string) {
	t.Helper()
	switch state {
	case "disabled":
		f.exec(t, `UPDATE users SET status='disabled' WHERE id=1`)
	case "deleted":
		f.exec(t, `UPDATE users SET deleted_at=NOW() WHERE id=1`)
	case "missing":
		f.exec(t, `DELETE FROM users WHERE id=1`)
	}
}
