//go:build unit

package repository

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func (f *admissionPGFixture) precheckedAccount(t *testing.T, shared bool) int64 {
	t.Helper()
	a := &service.Account{Platform: "openai", Type: "oauth", Status: "active", Schedulable: true, Priority: 71,
		GroupIDs: []int64{3}, Credentials: map[string]any{"access_token": "fixture", "plan_type": "pro"}, Extra: map[string]any{}}
	if shared {
		a.Extra = map[string]any{service.SharedPoolOwnerKey: int64(1), service.SharedPoolEnabledKey: true, service.SharedPoolDispatchConsentKey: true}
	}
	repo := &accountRepository{sql: f.db}
	require.NoError(t, repo.PrepareQualityAdmission(context.Background(), a))
	require.Equal(t, []int64{1}, a.GroupIDs)
	extra, err := json.Marshal(a.Extra)
	require.NoError(t, err)
	credentials, err := json.Marshal(a.Credentials)
	require.NoError(t, err)
	var id int64
	require.NoError(t, f.db.QueryRow(`INSERT INTO accounts(extra,credentials,priority) VALUES($1::jsonb,$2::jsonb,$3) RETURNING id`, string(extra), string(credentials), a.Priority).Scan(&id))
	for _, group := range a.GroupIDs {
		f.exec(t, `INSERT INTO account_groups(account_id,group_id,priority) VALUES($1,$2,$3)`, id, group, a.Priority)
	}
	if shared {
		f.exec(t, `INSERT INTO shared_pool_accounts(account_id) VALUES($1)`, id)
	}
	return id
}

func (f *admissionPGFixture) exhaust(t *testing.T, id int64, verdict string) {
	t.Helper()
	require.NoError(t, f.repo.Reconcile(context.Background()))
	for range f.policy.MaxAttempts {
		claim := f.claim(t)
		require.Equal(t, id, claim.AccountID)
		require.NoError(t, f.repo.Complete(context.Background(), claim, &service.QualityAdmissionResult{Verdict: verdict, Reason: "fixture reason"}))
	}
}

func TestQualityAdmissionPostgresPrecheckOriginalSuccessAndFailure(t *testing.T) {
	for _, shared := range []bool{false, true} {
		for _, outcome := range []string{"append", "replace", "incorrect", "unknown"} {
			t.Run(outcome+map[bool]string{true: "/shared", false: "/admin"}[shared], func(t *testing.T) {
				f := newAdmissionPGFixture(t)
				f.save(t, func(p *service.QualityAdmissionPolicy) {
					p.PrecheckEnabled = true
					p.MatchGroupIDs = []int64{3}
					if outcome == "replace" {
						p.MembershipMode = "replace"
					}
				})
				id := f.precheckedAccount(t, shared)
				require.NoError(t, f.repo.Reconcile(context.Background()))
				require.Equal(t, []int64{3}, admissionBindingIDs(f.candidate(t, id).Membership.Original))
				if outcome == "incorrect" || outcome == "unknown" {
					f.exhaust(t, id, outcome)
					require.Equal(t, "failed", f.candidate(t, id).Status)
					require.Equal(t, []int64{3}, f.groupIDs(t, id))
					require.False(t, f.candidate(t, id).Membership.ownsBindings())
					return
				}
				f.qualify(t, id)
				require.NoError(t, f.repo.Reconcile(context.Background()))
				want := []int64{2, 3}
				if outcome == "replace" {
					want = []int64{2}
				}
				require.Equal(t, want, f.groupIDs(t, id))
				f.exec(t, `UPDATE accounts SET status='disabled' WHERE id=$1`, id)
				require.NoError(t, f.repo.Reconcile(context.Background()))
				require.Equal(t, []int64{3}, f.groupIDs(t, id), "永久退出恢复真正原分组，不把待选组误当原组")
			})
		}
	}
}

func TestQualityAdmissionPostgresFailureGroupModesAndManualFallback(t *testing.T) {
	for _, mode := range []string{"append", "replace"} {
		t.Run(mode, func(t *testing.T) {
			f := newAdmissionPGFixture(t)
			f.exec(t, `INSERT INTO groups(id) VALUES(4)`)
			f.save(t, func(p *service.QualityAdmissionPolicy) {
				p.MembershipMode = mode
				p.FailureMode = "group"
				p.FailureGroupID = 3
			})
			f.exec(t, `UPDATE groups SET model_allowlist='{"enabled":true,"models":["gpt-4.1"]}' WHERE id=3`)
			id := f.account(t)
			f.exec(t, `INSERT INTO account_groups(account_id,group_id) VALUES($1,4)`, id)
			f.exhaust(t, id, "unknown")
			require.Equal(t, "failed", f.candidate(t, id).Status)
			want := []int64{3, 4}
			if mode == "replace" {
				want = []int64{3}
			}
			require.Equal(t, want, f.groupIDs(t, id))
			require.Contains(t, f.candidate(t, id).Reason, "检测未完成")
		})
	}
	t.Run("manual no fallback", func(t *testing.T) {
		f := newAdmissionPGFixture(t)
		id := f.account(t)
		f.exhaust(t, id, "incorrect")
		require.Equal(t, "conflict", f.candidate(t, id).Status)
		require.Equal(t, []int64{1}, f.groupIDs(t, id))
	})
	t.Run("shared current tier", func(t *testing.T) {
		f := newAdmissionPGFixture(t)
		f.exec(t, `UPDATE shared_pool_settings SET subscription_group_ids='{"openai":{"pro":[1,3]}}'`)
		f.exec(t, `UPDATE groups SET is_exclusive=TRUE WHERE id=3`)
		id := f.sharedAccount(t)
		f.exhaust(t, id, "incorrect")
		require.Equal(t, []int64{3}, f.groupIDs(t, id))
	})
}

func TestQualityAdmissionPostgresSharedTierCannotBeBypassed(t *testing.T) {
	for _, destination := range []string{"target", "failure", "original"} {
		t.Run(destination, func(t *testing.T) {
			f := newAdmissionPGFixture(t)
			f.exec(t, `UPDATE shared_pool_settings SET subscription_group_ids='{"openai":{"pro":[1]}}'`)
			f.save(t, func(p *service.QualityAdmissionPolicy) {
				p.PrecheckEnabled = true
				if destination == "failure" {
					p.FailureMode = "group"
					p.FailureGroupID = 3
				}
			})
			id := f.precheckedAccount(t, true)
			group := int64(3)
			if destination == "target" {
				group = 2
			}
			f.exec(t, `UPDATE groups SET is_exclusive=TRUE WHERE id=$1`, group)
			if destination == "target" {
				require.NoError(t, f.repo.Reconcile(context.Background()))
				claim, err := f.repo.Claim(context.Background())
				require.NoError(t, err)
				require.Nil(t, claim)
				require.Equal(t, "ineligible", f.candidate(t, id).Status)
			} else {
				f.exhaust(t, id, "incorrect")
				require.Equal(t, "conflict", f.candidate(t, id).Status)
			}
			require.Equal(t, []int64{1}, f.groupIDs(t, id))
		})
	}
}

func TestQualityAdmissionPostgresFailureDestinationRepairRetriesOnlyRouting(t *testing.T) {
	f := newAdmissionPGFixture(t)
	f.save(t, func(p *service.QualityAdmissionPolicy) { p.PrecheckEnabled = true })
	id := f.precheckedAccount(t, false)
	f.exec(t, `UPDATE groups SET status='disabled' WHERE id=3`)
	f.exhaust(t, id, "unknown")
	candidate := f.candidate(t, id)
	require.Equal(t, "conflict", candidate.Status)
	require.True(t, candidate.Membership.RoutingPending)
	f.exec(t, `UPDATE groups SET status='active' WHERE id=3`)
	f.exec(t, `UPDATE groups SET status='disabled' WHERE id=2`)
	f.exec(t, `UPDATE quality_admission_candidates SET next_check_at=NOW() WHERE account_id=$1`, id)
	claim, err := f.repo.Claim(context.Background())
	require.NoError(t, err)
	require.Nil(t, claim)
	require.Equal(t, "failed", f.candidate(t, id).Status)
	require.Equal(t, f.policy.MaxAttempts, f.candidate(t, id).Attempts)
	require.Equal(t, []int64{3}, f.groupIDs(t, id))
}

func TestQualityAdmissionPostgresSharedSettingsErrorsAreNotCompatibilityFailures(t *testing.T) {
	t.Run("exclusive target lookup", func(t *testing.T) {
		f := newAdmissionPGFixture(t)
		id := f.sharedAccount(t)
		f.exec(t, `UPDATE groups SET is_exclusive=TRUE WHERE id=2`)
		require.NoError(t, f.repo.Reconcile(context.Background()))
		f.exec(t, `ALTER TABLE shared_pool_settings RENAME TO fixture_unavailable_settings`)
		_, err := f.repo.Claim(context.Background())
		require.ErrorContains(t, err, "shared_pool_settings")
		require.Equal(t, "pending", f.candidate(t, id).Status)
		require.Zero(t, f.candidate(t, id).Attempts)
	})
	t.Run("original fallback lookup", func(t *testing.T) {
		f := newAdmissionPGFixture(t)
		f.save(t, func(p *service.QualityAdmissionPolicy) { p.MaxAttempts = 2; p.RequiredPasses = 2 })
		id := f.sharedAccount(t)
		require.NoError(t, f.repo.Reconcile(context.Background()))
		first := f.claim(t)
		require.NoError(t, f.repo.Complete(context.Background(), first, &service.QualityAdmissionResult{Verdict: "incorrect"}))
		last := f.claim(t)
		f.exec(t, `ALTER TABLE shared_pool_settings RENAME TO fixture_unavailable_settings`)
		err := f.repo.Complete(context.Background(), last, &service.QualityAdmissionResult{Verdict: "incorrect"})
		require.ErrorContains(t, err, "shared_pool_settings")
		require.Equal(t, "checking", f.candidate(t, id).Status)
		require.Equal(t, []int64{1}, f.groupIDs(t, id))
	})
}

func TestQualityAdmissionPostgresManualOriginalFallbackUsesCurrentOtherGroups(t *testing.T) {
	f := newAdmissionPGFixture(t)
	id := f.account(t)
	f.exhaust(t, id, "incorrect")
	require.Equal(t, "conflict", f.candidate(t, id).Status)
	f.exec(t, `INSERT INTO account_groups(account_id,group_id,priority,allowed_models) VALUES($1,3,17,'["gpt-4.1"]')`, id)
	f.exec(t, `UPDATE quality_admission_candidates SET next_check_at=NOW() WHERE account_id=$1`, id)
	claim, err := f.repo.Claim(context.Background())
	require.NoError(t, err)
	require.Nil(t, claim)
	require.Equal(t, "failed", f.candidate(t, id).Status)
	require.Equal(t, []int64{3}, f.groupIDs(t, id))
	var priority int
	var models string
	require.NoError(t, f.db.QueryRow(`SELECT priority,allowed_models FROM account_groups WHERE account_id=$1 AND group_id=3`, id).Scan(&priority, &models))
	require.Equal(t, 17, priority)
	require.JSONEq(t, `["gpt-4.1"]`, models)
}
