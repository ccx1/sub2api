//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestPaidSubscriptionRestartFulfillmentReplayPreservesPostPaymentUsage(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	ensurePaymentAuditOrderActionUniqueIndex(t, ctx, client)
	now := time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)
	order := createPaymentFulfillmentSubscriptionOrder(t, ctx, client, OrderStatusPaid, now)
	order, err := client.PaymentOrder.UpdateOneID(order.ID).SetSubscriptionRenewalMode("restart").Save(ctx)
	require.NoError(t, err)
	repo := newSubscriptionUserSubRepoStub()
	repo.seed(&UserSubscription{ID: 99, UserID: order.UserID, GroupID: 7,
		StartsAt: now.AddDate(0, 0, -5), ExpiresAt: now.AddDate(0, 0, 60),
		Status: SubscriptionStatusActive, DailyUsageUSD: 9})
	groupRepo := &subscriptionGroupRepoStub{group: &Group{ID: 7, Status: payment.EntityStatusActive, SubscriptionType: SubscriptionTypeSubscription}}
	subscriptions := NewSubscriptionService(groupRepo, repo, nil, nil, nil)
	subscriptions.now = func() time.Time { return now }
	svc := &PaymentService{entClient: client, groupRepo: groupRepo, subscriptionSvc: subscriptions}
	require.NoError(t, svc.ensurePaymentSubscriptionAssigned(ctx, order, 7, 30))
	sub, err := repo.GetByID(ctx, 99)
	require.NoError(t, err)
	require.Equal(t, now.AddDate(0, 0, 30), sub.ExpiresAt)
	require.Zero(t, sub.DailyUsageUSD)
	sub.DailyUsageUSD = 3
	require.NoError(t, repo.Update(ctx, sub))
	subscriptions.now = func() time.Time { return now.AddDate(0, 0, 1) }
	require.NoError(t, svc.ensurePaymentSubscriptionAssigned(ctx, order, 7, 30))
	replayed, err := repo.GetByID(ctx, 99)
	require.NoError(t, err)
	require.Equal(t, sub.ExpiresAt, replayed.ExpiresAt)
	require.Equal(t, 3.0, replayed.DailyUsageUSD)
}
