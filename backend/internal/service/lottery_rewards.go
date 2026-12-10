package service

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/internal/lottery"
	app "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type LotteryRewards struct {
	client        *ent.Client
	groups        GroupRepository
	subscriptions *SubscriptionService
	billing       *BillingCacheService
	auth          APIKeyAuthCacheInvalidator
}

func NewLotteryRewards(client *ent.Client, groups GroupRepository, subscriptions *SubscriptionService, billing *BillingCacheService, auth APIKeyAuthCacheInvalidator) *LotteryRewards {
	return &LotteryRewards{client: client, groups: groups, subscriptions: subscriptions, billing: billing, auth: auth}
}

func (r *LotteryRewards) ValidatePrize(ctx context.Context, prize lottery.Prize) (lottery.Prize, error) {
	if prize.Type == lottery.PrizeCoupon {
		return r.validateCouponPrize(ctx, prize)
	}
	if prize.Type != lottery.PrizeSubscription {
		return prize, nil
	}
	if prize.GroupID == nil || prize.Days < 1 || prize.Days > MaxValidityDays {
		return prize, app.BadRequest("LOTTERY_INVALID_GROUP", "请选择有效订阅分组和订阅天数")
	}
	group, err := r.groups.GetByID(ctx, *prize.GroupID)
	if err != nil {
		return prize, fmt.Errorf("load lottery subscription group: %w", err)
	}
	if !group.IsSubscriptionType() || group.Status != StatusActive || group.ExclusiveOwnerUserID != nil || group.IsSharedPool {
		return prize, app.BadRequest("LOTTERY_INVALID_GROUP", "抽奖订阅须为有效的非托管订阅分组")
	}
	prize.GroupName = group.Name
	return prize, nil
}

func (r *LotteryRewards) Grant(ctx context.Context, grant lottery.RewardGrant) error {
	if ent.TxFromContext(ctx) == nil {
		return fmt.Errorf("lottery reward requires the owning transaction")
	}
	switch grant.Prize.Type {
	case lottery.PrizeBalance:
		return r.addBalance(ctx, grant)
	case lottery.PrizeCoupon:
		return r.issueCoupon(ctx, grant)
	case lottery.PrizeSubscription:
		prize, err := r.ValidatePrize(ctx, grant.Prize)
		if err != nil {
			return err
		}
		_, _, err = r.subscriptions.assignOrRenewPaidSubscription(ctx, &AssignSubscriptionInput{
			UserID: grant.UserID, GroupID: *prize.GroupID, ValidityDays: prize.Days,
			Notes: "lottery:" + grant.Source,
		}, SubscriptionRenewalModeExtend, true)
		return err
	default:
		return app.BadRequest("LOTTERY_REWARD_TYPE", "该奖品不支持自动发放权益")
	}
}

func (r *LotteryRewards) addBalance(ctx context.Context, grant lottery.RewardGrant) error {
	userID, amount := grant.UserID, grant.Prize.Amount
	if amount <= 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return app.BadRequest("LOTTERY_INVALID_REWARD", "余额奖励必须大于零")
	}
	// 奖励只增加可用余额，不累计充值；即使尚未填平负余额也应正常发放。
	n, err := ent.TxFromContext(ctx).Client().User.Update().
		Where(user.IDEQ(userID), user.DeletedAtIsNil()).AddBalance(amount).Save(ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrUserNotFound
	}
	return recordLotteryBalanceHistory(ctx, grant)
}

func (r *LotteryRewards) AfterCommit(_ context.Context, userID int64, prizes []lottery.Prize) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if r.auth != nil {
		r.auth.InvalidateAuthCacheByUserID(ctx, userID)
	}
	if r.billing != nil {
		if err := r.billing.InvalidateUserBalance(ctx, userID); err != nil {
			slog.Warn("lottery balance cache invalidation failed", "user_id", userID, "error", err)
		}
	}
	seen := map[int64]bool{}
	for _, prize := range prizes {
		if prize.Type != lottery.PrizeSubscription || prize.GroupID == nil || seen[*prize.GroupID] {
			continue
		}
		seen[*prize.GroupID] = true
		if err := r.subscriptions.invalidateSubscriptionCaches(userID, *prize.GroupID); err != nil {
			slog.Warn("lottery subscription cache invalidation failed", "user_id", userID, "error", err)
		}
	}
}
