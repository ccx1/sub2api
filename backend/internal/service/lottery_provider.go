package service

import (
	"database/sql"

	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/lottery"
)

func ProvideLotteryService(client *ent.Client, db *sql.DB, groups GroupRepository, subscriptions *SubscriptionService, billing *BillingCacheService, auth APIKeyAuthCacheInvalidator) *lottery.Service {
	rewards := NewLotteryRewards(client, groups, subscriptions, billing, auth)
	return lottery.NewService(client, db, rewards)
}
