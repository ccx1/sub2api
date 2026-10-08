//go:build unit

package repository

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func (f *admissionPGFixture) exclusiveAccount(t *testing.T, configured bool) int64 {
	t.Helper()
	id := f.account(t)
	f.exec(t, `INSERT INTO groups(id,is_exclusive,exclusive_owner_user_id) VALUES(9,TRUE,1) ON CONFLICT DO NOTHING`)
	f.exec(t, `INSERT INTO shared_pool_accounts(account_id,enabled,exclusive_mode,upstream_identity,upstream_identity_source) VALUES($1,FALSE,TRUE,'fixture-identity','admin')`, id)
	f.exec(t, `INSERT INTO exclusive_account_grants(account_id,owner_user_id,group_id,upstream_identity,expires_at)
		VALUES($1,1,9,'fixture-identity',NOW()+INTERVAL '1 day')`, id)
	f.exec(t, `UPDATE accounts SET extra=jsonb_build_object('shared_pool_owner_id',1,'shared_pool_enabled',FALSE,
		'shared_pool_dispatch_consent',FALSE,'exclusive_mode',TRUE,'exclusive_active',TRUE,'exclusive_group_id',9,
		'exclusive_expires_at',to_char(NOW()+INTERVAL '1 day','YYYY-MM-DD"T"HH24:MI:SS"Z"')) WHERE id=$1`, id)
	if configured {
		f.configureExclusive(t)
	}
	f.activateExclusive(t, id)
	return id
}

func (f *admissionPGFixture) configureExclusive(t *testing.T) {
	f.exec(t, `UPDATE exclusive_hosting_settings SET config='{"enabled":true,"quality_rule_ids":{"openai":{"*":1}}}' WHERE id=1`)
}

func (f *admissionPGFixture) activateExclusive(t *testing.T, id int64) {
	t.Helper()
	tx, err := f.db.BeginTx(context.Background(), nil)
	require.NoError(t, err)
	defer tx.Rollback()
	require.NoError(t, lockAdmissionRules(t.Context(), tx))
	a, err := lockAdmissionAccount(t.Context(), tx, id)
	require.NoError(t, err)
	require.NoError(t, reconcileExclusiveQualityAdmission(t.Context(), tx, a.Account, 9))
	require.NoError(t, tx.Commit())
}

func (f *admissionPGFixture) assertExclusiveSelfAvailable(t *testing.T, id int64) {
	t.Helper()
	var schedulable, disabled, shared bool
	var raw []byte
	require.NoError(t, f.db.QueryRow(`SELECT a.schedulable,s.admin_disabled,s.enabled,a.extra FROM accounts a JOIN shared_pool_accounts s ON s.account_id=a.id WHERE a.id=$1`, id).Scan(&schedulable, &disabled, &shared, &raw))
	a := &service.Account{Status: service.StatusActive, Schedulable: schedulable}
	require.NoError(t, json.Unmarshal(raw, &a.Extra))
	require.False(t, disabled)
	require.False(t, shared)
	require.True(t, a.IsSchedulable())
	require.Contains(t, f.groupIDs(t, id), int64(9))
}

func TestQualityAdmissionExclusivePostgresDualGroupsAndFailureSelfUse(t *testing.T) {
	for _, mode := range []string{"append", "replace"} {
		t.Run(mode, func(t *testing.T) {
			f := newAdmissionPGFixture(t)
			f.save(t, func(p *service.QualityAdmissionPolicy) { p.MembershipMode = mode; p.ContinuousCheckEnabled = true })
			id := f.exclusiveAccount(t, true)
			require.Equal(t, []int64{1, 9}, f.groupIDs(t, id))
			f.qualify(t, id)
			require.NoError(t, f.repo.Reconcile(t.Context()))
			require.Equal(t, []int64{2, 9}, f.groupIDs(t, id))
			f.assertExclusiveSelfAvailable(t, id)
			f.exec(t, `UPDATE quality_admission_candidates SET next_check_at=NOW() WHERE account_id=$1`, id)
			claim, err := f.repo.Claim(t.Context())
			require.NoError(t, err)
			require.NotNil(t, claim)
			require.NoError(t, f.repo.Complete(t.Context(), claim, &service.QualityAdmissionResult{Verdict: "incorrect"}))
			require.Equal(t, []int64{1, 9}, f.groupIDs(t, id))
			require.Equal(t, "pending", f.candidate(t, id).Status)
			f.assertExclusiveSelfAvailable(t, id)
		})
	}
}

func TestQualityAdmissionExclusivePostgresFailedAndUnknownDoNotDisable(t *testing.T) {
	for _, verdict := range []string{"incorrect", "unknown"} {
		t.Run(verdict, func(t *testing.T) {
			f := newAdmissionPGFixture(t)
			f.save(t, func(p *service.QualityAdmissionPolicy) { p.MaxAttempts = 2; p.MembershipMode = "replace" })
			id := f.exclusiveAccount(t, true)
			for range 2 {
				claim := f.claim(t)
				require.NoError(t, f.repo.Complete(t.Context(), claim, &service.QualityAdmissionResult{Verdict: verdict}))
			}
			require.Equal(t, "failed", f.candidate(t, id).Status)
			require.Equal(t, []int64{9}, f.groupIDs(t, id))
			f.assertExclusiveSelfAvailable(t, id)
		})
	}
}

func TestQualityAdmissionExclusivePostgresUnconfiguredThenDiscovered(t *testing.T) {
	f := newAdmissionPGFixture(t)
	id := f.exclusiveAccount(t, false)
	require.Equal(t, []int64{9}, f.groupIDs(t, id))
	f.assertExclusiveSelfAvailable(t, id)
	require.NoError(t, f.repo.Reconcile(t.Context()))
	var count int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM quality_admission_candidates WHERE account_id=$1`, id).Scan(&count))
	require.Zero(t, count)
	f.configureExclusive(t)
	require.NoError(t, f.repo.Reconcile(t.Context()))
	require.Equal(t, "pending", f.candidate(t, id).Status)
	require.Equal(t, []int64{1, 9}, f.groupIDs(t, id))
}

func TestQualityAdmissionExclusivePostgresUnavailableRuleDoesNotBlockSelf(t *testing.T) {
	f := newAdmissionPGFixture(t)
	f.configureExclusive(t)
	f.exec(t, `UPDATE groups SET status='disabled' WHERE id=1`)
	id := f.exclusiveAccount(t, true)
	require.Equal(t, []int64{9}, f.groupIDs(t, id))
	f.assertExclusiveSelfAvailable(t, id)
}

func TestQualityAdmissionExclusivePostgresPrecheckFencePreservesPrivate(t *testing.T) {
	f := newAdmissionPGFixture(t)
	id := f.exclusiveAccount(t, false)
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.PrecheckEnabled = true })
	tx, err := f.db.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	a, err := lockAdmissionAccount(t.Context(), tx, id)
	require.NoError(t, err)
	a.GroupIDs = []int64{9}
	repo := &accountRepository{sql: f.db}
	require.NoError(t, repo.PrepareQualityAdmission(t.Context(), a.Account))
	require.ElementsMatch(t, []int64{1, 9}, a.GroupIDs)
	marker, err := fenceAccountAdmission(t.Context(), tx, a.Account, a.GroupIDs)
	require.NoError(t, err)
	require.NotNil(t, marker)
	a.Extra[service.ExclusiveModeKey] = false
	_, err = fenceAccountAdmission(t.Context(), tx, a.Account, a.GroupIDs)
	require.ErrorContains(t, err, "QUALITY_ADMISSION_PRECHECK_CHANGED")
}

func TestQualityAdmissionExclusivePostgresRevocationFencesLateResult(t *testing.T) {
	for _, change := range []string{"revoke", "expire", "identity", "credentials"} {
		t.Run(change, func(t *testing.T) {
			f := newAdmissionPGFixture(t)
			id := f.exclusiveAccount(t, true)
			claim := f.claim(t)
			allowed, err := f.repo.QualityAdmissionClaimAuthorized(t.Context(), claim)
			require.NoError(t, err)
			require.True(t, allowed)
			switch change {
			case "revoke":
				f.exec(t, `UPDATE exclusive_account_grants SET revoked_at=NOW() WHERE account_id=$1`, id)
			case "expire":
				f.exec(t, `UPDATE exclusive_account_grants SET expires_at=NOW()-INTERVAL '1 second' WHERE account_id=$1`, id)
			case "identity":
				f.exec(t, `UPDATE shared_pool_accounts SET upstream_identity='changed' WHERE account_id=$1`, id)
			case "credentials":
				f.exec(t, `UPDATE accounts SET credentials=credentials||'{"chatgpt_account_id":"other","chatgpt_user_id":"other"}' WHERE id=$1`, id)
			}
			if change != "credentials" {
				allowed, err = f.repo.QualityAdmissionClaimAuthorized(t.Context(), claim)
				require.NoError(t, err)
				require.False(t, allowed)
			}
			require.NoError(t, f.repo.Complete(t.Context(), claim, &service.QualityAdmissionResult{Verdict: "correct"}))
			require.Zero(t, f.candidate(t, id).ConsecutivePasses)
			require.NotContains(t, f.groupIDs(t, id), int64(2))
			require.Contains(t, f.groupIDs(t, id), int64(9))
		})
	}
}

func TestQualityAdmissionExclusivePostgresCapacityAndResetAreAtomic(t *testing.T) {
	f := newAdmissionPGFixture(t)
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.MaxMembers = 1 })
	id := f.exclusiveAccount(t, true)
	f.qualify(t, id)
	require.NoError(t, f.repo.Reconcile(t.Context()))
	other := f.account(t)
	f.qualify(t, other)
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- f.repo.Reconcile(context.Background()) }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	require.Equal(t, "standby", f.candidate(t, other).Status)
	snapshot, err := f.repo.Snapshot(t.Context(), 1, 20)
	require.NoError(t, err)
	require.Equal(t, 1, snapshot.Summary.Members)
	f.exec(t, `ALTER TABLE quality_admission_candidates ADD CONSTRAINT reject_reset CHECK(status<>'pending') NOT VALID`)
	tx, err := f.db.Begin()
	require.NoError(t, err)
	a, err := lockAdmissionAccount(t.Context(), tx, id)
	require.NoError(t, err)
	require.Error(t, reconcileExclusiveQualityAdmission(t.Context(), tx, a.Account, 9))
	require.NoError(t, tx.Rollback())
	require.Equal(t, "admitted", f.candidate(t, id).Status)
	require.Equal(t, []int64{2, 9}, f.groupIDs(t, id))
	f.exec(t, `ALTER TABLE quality_admission_candidates DROP CONSTRAINT reject_reset`)
	f.exec(t, `UPDATE quality_admission_candidates SET status='checking',lease='stale',lease_until=NOW()+INTERVAL '1 minute',lease_revision=$2 WHERE account_id=$1`, id, f.policy.Revision)
	stale := &service.QualityAdmissionClaim{AccountID: id, Lease: "stale", Policy: *f.policy}
	f.activateExclusive(t, id)
	require.NoError(t, f.repo.Complete(t.Context(), stale, &service.QualityAdmissionResult{Verdict: "correct"}))
	require.Zero(t, f.candidate(t, id).ConsecutivePasses)
	require.WithinDuration(t, time.Now(), *f.candidate(t, id).NextCheckAt, time.Minute)
}

func TestQualityAdmissionExclusivePostgresProbeLeaseChangesRejectBeforeOutbound(t *testing.T) {
	for _, change := range []string{"rule", "lease", "membership"} {
		t.Run(change, func(t *testing.T) {
			f := newAdmissionPGFixture(t)
			id := f.exclusiveAccount(t, true)
			claim := f.claim(t)
			switch change {
			case "rule":
				f.exec(t, `UPDATE quality_admission_rules SET config=config||'{"enabled":false}' WHERE id=1`)
			case "lease":
				f.exec(t, `UPDATE quality_admission_candidates SET lease='new-lease' WHERE account_id=$1`, id)
			case "membership":
				f.exec(t, `DELETE FROM account_groups WHERE account_id=$1 AND group_id=1`, id)
			}
			allowed, err := f.repo.QualityAdmissionClaimAuthorized(t.Context(), claim)
			require.NoError(t, err)
			require.False(t, allowed)
			f.assertExclusiveSelfAvailable(t, id)
		})
	}
}
