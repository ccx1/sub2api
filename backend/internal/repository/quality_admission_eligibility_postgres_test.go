//go:build unit

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestQualityAdmissionPostgresDiscoveryBoundaries(t *testing.T) {
	f := newAdmissionPGFixture(t)
	old := f.account(t)
	f.exec(t, `UPDATE accounts SET created_at=NOW()-INTERVAL '1 day' WHERE id=$1`, old)
	key := f.account(t)
	f.exec(t, `UPDATE accounts SET type='apikey' WHERE id=$1`, key)
	shadow := f.account(t)
	f.exec(t, `UPDATE accounts SET parent_account_id=$2 WHERE id=$1`, shadow, old)
	disabled := f.account(t)
	f.exec(t, `UPDATE accounts SET status='disabled' WHERE id=$1`, disabled)
	live := f.account(t)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	snapshot, err := f.repo.Snapshot(context.Background(), 1, 20)
	require.NoError(t, err)
	require.Equal(t, 2, snapshot.Total)
	require.Equal(t, "pending", f.candidate(t, live).Status)
	require.Equal(t, "pending", f.candidate(t, old).Status, "按待选组处理旧账号，不再依赖创建日期")
	f.exec(t, `UPDATE accounts SET status='active' WHERE id=$1`, disabled)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	snapshot, err = f.repo.Snapshot(context.Background(), 1, 20)
	require.NoError(t, err)
	require.Equal(t, 3, snapshot.Total)
	activation := *f.policy.ActivatedAt
	forged := time.Now().Add(-24 * time.Hour)
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.ActivatedAt = &forged; p.Generation = 999; p.MaxMembers = 4 })
	require.WithinDuration(t, activation, *f.policy.ActivatedAt, time.Microsecond)
	require.NotEqual(t, int64(999), f.policy.Generation)
}

func TestQualityAdmissionPostgresAccountEligibilityRecheckedBeforeAdmission(t *testing.T) {
	cases := []struct{ name, update string }{
		{"expired", `UPDATE accounts SET expires_at=NOW()-INTERVAL '1 second',auto_pause_on_expired=FALSE WHERE id=$1`},
		{"deleted", `UPDATE accounts SET deleted_at=NOW() WHERE id=$1`},
		{"stopped", `UPDATE accounts SET schedulable=FALSE WHERE id=$1`},
		{"mapped", `UPDATE accounts SET credentials=credentials||'{"model_mapping":{"gpt-5.5":"gpt-4.1"}}' WHERE id=$1`},
		{"ownership_missing", `UPDATE accounts SET extra='{"shared_pool_owner_id":1,"shared_pool_enabled":true,"shared_pool_dispatch_consent":true}' WHERE id=$1`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newAdmissionPGFixture(t)
			id := f.account(t)
			f.qualify(t, id)
			f.exec(t, tc.update, id)
			require.NoError(t, f.repo.Reconcile(context.Background()))
			require.Equal(t, "ineligible", f.candidate(t, id).Status)
			require.Equal(t, []int64{1}, f.groupIDs(t, id))
		})
	}
}

func TestQualityAdmissionPostgresTargetEligibilityAndPause(t *testing.T) {
	cases := []struct{ name, update string }{
		{"platform", `UPDATE groups SET platform='anthropic' WHERE id=2`},
		{"subscription", `UPDATE groups SET subscription_type='subscription' WHERE id=2`},
		{"deleted", `UPDATE groups SET deleted_at=NOW() WHERE id=2`},
		{"allowlist", `UPDATE groups SET model_allowlist='{"enabled":true,"models":["gpt-4.1"]}' WHERE id=2`},
		{"shared_exclusive", `UPDATE groups SET is_shared_pool=TRUE,is_exclusive=TRUE WHERE id=2`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newAdmissionPGFixture(t)
			id := f.account(t)
			f.qualify(t, id)
			require.NoError(t, f.repo.Reconcile(context.Background()))
			f.exec(t, tc.update)
			require.NoError(t, f.repo.Reconcile(context.Background()))
			require.Equal(t, "ineligible", f.candidate(t, id).Status)
			require.Equal(t, []int64{1}, f.groupIDs(t, id))
			invalid := *f.policy
			_, err := f.repo.SavePolicy(context.Background(), &invalid)
			require.ErrorContains(t, err, "QUALITY_ADMISSION_GROUP")
			f.save(t, func(p *service.QualityAdmissionPolicy) { p.Enabled = false })
			require.False(t, f.policy.Enabled)
		})
	}
}

func TestQualityAdmissionPostgresManualTargetIsNeverOwned(t *testing.T) {
	f := newAdmissionPGFixture(t)
	id := f.account(t)
	f.exec(t, `INSERT INTO account_groups(account_id,group_id,priority) VALUES($1,2,17)`, id)
	f.qualify(t, id)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, "conflict", f.candidate(t, id).Status)
	f.exec(t, `UPDATE accounts SET status='disabled' WHERE id=$1`, id)
	require.NoError(t, f.repo.Reconcile(context.Background()))
	require.Equal(t, []int64{1, 2}, f.groupIDs(t, id))
}

func TestQualityAdmissionPostgresUnavailableManualMembersLeaveVacancies(t *testing.T) {
	cases := []struct{ name, update string }{
		{"disabled", `UPDATE accounts SET status='disabled' WHERE id=$1`},
		{"stopped", `UPDATE accounts SET schedulable=FALSE WHERE id=$1`},
		{"expired", `UPDATE accounts SET expires_at=NOW()-INTERVAL '1 day',auto_pause_on_expired=FALSE WHERE id=$1`},
		{"shared_paused", `UPDATE shared_pool_accounts SET enabled=FALSE WHERE account_id=$1`},
		{"shared_no_consent", `UPDATE accounts SET extra=extra||'{"shared_pool_dispatch_consent":false}' WHERE id=$1`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newAdmissionPGFixture(t)
			f.save(t, func(p *service.QualityAdmissionPolicy) { p.MaxMembers = 1 })
			manual := f.account(t)
			f.exec(t, `UPDATE accounts SET created_at=NOW()-INTERVAL '1 day',extra='{"shared_pool_owner_id":1,"shared_pool_enabled":true,"shared_pool_dispatch_consent":true}' WHERE id=$1`, manual)
			f.exec(t, `INSERT INTO shared_pool_accounts(account_id) VALUES($1)`, manual)
			f.exec(t, `INSERT INTO account_groups(account_id,group_id) VALUES($1,2)`, manual)
			f.exec(t, `DELETE FROM account_groups WHERE account_id=$1 AND group_id=1`, manual)
			candidate := f.account(t)
			f.qualify(t, candidate)
			require.NoError(t, f.repo.Reconcile(context.Background()))
			require.Equal(t, "standby", f.candidate(t, candidate).Status)
			f.exec(t, tc.update, manual)
			require.NoError(t, f.repo.Reconcile(context.Background()))
			require.Equal(t, "admitted", f.candidate(t, candidate).Status)
			require.Equal(t, []int64{2}, f.groupIDs(t, manual), "人工关系不能因失效被删除")
			snapshot, err := f.repo.Snapshot(context.Background(), 1, 20)
			require.NoError(t, err)
			require.Equal(t, 1, snapshot.Summary.Members)
		})
	}
}
