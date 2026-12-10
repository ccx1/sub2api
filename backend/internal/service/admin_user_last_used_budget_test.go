//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type userLastUsedBudgetRepo struct {
	userRepoStubForListUsers
	budget time.Duration
	parent context.Context
}

func (r *userLastUsedBudgetRepo) GetLatestUsedAtByUserIDs(ctx context.Context, _ []int64) (map[int64]*time.Time, error) {
	deadline, ok := ctx.Deadline()
	if ok {
		r.budget = time.Until(deadline)
	}
	return nil, context.DeadlineExceeded
}
func TestAdminLastUsedHasIndependentBudgetAndFailureIsSecondary(t *testing.T) {
	repo := &userLastUsedBudgetRepo{userRepoStubForListUsers: userRepoStubForListUsers{users: []User{{ID: 1, Balance: 7}}}}
	svc := &adminServiceImpl{userRepo: repo}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	users, total, err := svc.ListUsers(ctx, 1, 20, UserListFilters{}, "", "")
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, 7.0, users[0].Balance)
	require.Positive(t, repo.budget)
	require.LessOrEqual(t, repo.budget, 2*time.Second)
	require.NoError(t, ctx.Err())
}
