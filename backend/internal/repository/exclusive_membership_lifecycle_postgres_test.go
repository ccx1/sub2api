//go:build unit

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func exclusiveMembershipFixture(t *testing.T, admitted bool) (*exclusivePGFixture, int64, *service.ExclusiveActivationResult) {
	t.Helper()
	f := newExclusivePG(t)
	policy := service.DefaultQualityAdmissionPolicy()
	policy.Enabled, policy.SourceGroupID, policy.TargetGroupID = true, 1, 2
	policy.ModelID, policy.RequiredPasses, policy.ContinuousCheckEnabled = "gpt-5.5", 1, true
	var err error
	f.policy, err = f.repo.SavePolicy(t.Context(), &policy)
	require.NoError(t, err)
	f.configureExclusive(t)
	id := f.shared(t, 1, "membership")
	activation := f.activate(t, f.code(t, 1), id, "initial")
	if admitted {
		f.qualify(t, id)
		require.NoError(t, f.repo.Reconcile(t.Context()))
		require.Equal(t, "admitted", f.candidate(t, id).Status)
	}
	return f, id, activation
}

func finishExclusiveMembership(t *testing.T, f *exclusivePGFixture, activation *service.ExclusiveActivationResult, action string) {
	t.Helper()
	if action == "revoke" {
		require.NoError(t, f.exclusive.Revoke(t.Context(), 1, activation.Activation.ID, "membership test"))
		return
	}
	f.exec(t, `UPDATE exclusive_account_grants SET expires_at=NOW()-INTERVAL '1 second' WHERE account_id=$1`, activation.Activation.AccountID)
	count, err := f.exclusive.FinalizeExpired(t.Context(), 50)
	require.NoError(t, err)
	require.Equal(t, 1, count)
}

func TestExclusivePostgresMembershipFingerprintSurvivesLifecycle(t *testing.T) {
	for _, action := range []string{"expire", "revoke"} {
		for _, phase := range []string{"pending", "admitted"} {
			for _, mutation := range []string{"none", "priority", "models", "recreated"} {
				t.Run(action+"/"+phase+"/"+mutation, func(t *testing.T) {
					f, id, activation := exclusiveMembershipFixture(t, phase == "admitted")
					stage := int64(1)
					if phase == "admitted" {
						stage = 2
					}
					mutateExclusiveStage(t, f, id, stage, mutation)
					finishExclusiveMembership(t, f, activation, action)
					assertExclusiveMembershipFinished(t, f, id, stage, mutation)
					newActivation := f.activate(t, f.code(t, 1), id, "renewed")
					require.True(t, newActivation.Exclusive.Usable)
					require.False(t, newActivation.Exclusive.BorrowReady)
					if mutation == "none" {
						require.Equal(t, "pending", f.candidate(t, id).Status)
						require.ElementsMatch(t, []int64{1, activation.Exclusive.GroupID}, f.groupIDs(t, id))
					} else {
						require.Equal(t, "conflict", f.candidate(t, id).Status)
						require.ElementsMatch(t, []int64{stage, activation.Exclusive.GroupID}, f.groupIDs(t, id))
						claim, err := f.repo.Claim(context.Background())
						require.NoError(t, err)
						require.Nil(t, claim)
					}
				})
			}
		}
	}
}

func mutateExclusiveStage(t *testing.T, f *exclusivePGFixture, id, stage int64, mutation string) {
	t.Helper()
	switch mutation {
	case "priority":
		f.exec(t, `UPDATE account_groups SET priority=priority+1 WHERE account_id=$1 AND group_id=$2`, id, stage)
	case "models":
		f.exec(t, `UPDATE account_groups SET allowed_models='["manual-model"]' WHERE account_id=$1 AND group_id=$2`, id, stage)
	case "recreated":
		f.exec(t, `UPDATE account_groups SET created_at=created_at+INTERVAL '1 second' WHERE account_id=$1 AND group_id=$2`, id, stage)
	}
}

func assertExclusiveMembershipFinished(t *testing.T, f *exclusivePGFixture, id, stage int64, mutation string) {
	t.Helper()
	state, err := f.exclusive.ExclusiveAccountState(t.Context(), id)
	require.NoError(t, err)
	require.False(t, state.Active)
	require.False(t, state.BorrowReady)
	candidate := f.candidate(t, id)
	require.Nil(t, candidate.QualifiedAt)
	require.Nil(t, candidate.AdmittedAt)
	require.Empty(t, candidate.Lease)
	require.Nil(t, candidate.NextCheckAt)
	if mutation == "none" {
		require.Empty(t, f.groupIDs(t, id))
		require.Equal(t, "ineligible", candidate.Status)
		return
	}
	require.Equal(t, []int64{stage}, f.groupIDs(t, id))
	require.Equal(t, "conflict", candidate.Status)
	require.Contains(t, candidate.Reason, "保留冲突快照")
	require.NotNil(t, candidate.Membership.Source)
}
