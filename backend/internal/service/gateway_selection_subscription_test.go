//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestGatewayResolveSelectionSubscriptionScopesEffectiveGroup(t *testing.T) {
	group := &Group{ID: 22, SubscriptionType: SubscriptionTypeSubscription}
	valid := &UserSubscription{ID: 1, UserID: 11, GroupID: 22, Status: SubscriptionStatusActive, ExpiresAt: time.Now().Add(time.Hour)}
	for _, tc := range []struct {
		name    string
		change  func(*UserSubscription)
		failure error
	}{
		{"active", func(*UserSubscription) {}, nil},
		{"wrong_user", func(s *UserSubscription) { s.UserID = 99 }, ErrSubscriptionNotFound},
		{"old_group", func(s *UserSubscription) { s.GroupID = 21 }, ErrSubscriptionNotFound},
		{"expired", func(s *UserSubscription) { s.ExpiresAt = time.Now().Add(-time.Hour) }, ErrSubscriptionNotFound},
		{"repo_failure", func(*UserSubscription) {}, errors.New("synthetic lookup failure")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sub := *valid
			tc.change(&sub)
			repo := &userSubRepoStubForGroupUpdate{getActiveSub: &sub}
			if tc.name == "repo_failure" {
				repo.getActiveErr = tc.failure
			}
			svc := &GatewayService{userSubRepo: repo}
			got, err := svc.ResolveSelectionSubscription(context.Background(), 11, group)
			if tc.failure != nil {
				require.ErrorIs(t, err, tc.failure)
				require.Nil(t, got)
			} else {
				require.NoError(t, err)
				require.Equal(t, valid, got)
			}
			require.Equal(t, int64(11), repo.calledUserID)
			require.Equal(t, int64(22), repo.calledGroupID)
		})
	}
	_, err := (&GatewayService{}).ResolveSelectionSubscription(context.Background(), 11, group)
	require.ErrorIs(t, err, ErrSubscriptionNotFound)
	got, err := (&GatewayService{}).ResolveSelectionSubscription(context.Background(), 11, &Group{ID: 23})
	require.NoError(t, err)
	require.Nil(t, got)
}
