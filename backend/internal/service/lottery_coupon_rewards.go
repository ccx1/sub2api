package service

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/coupon"
	"github.com/Wei-Shaw/sub2api/internal/lottery"
	app "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

func (r *LotteryRewards) validateCouponPrize(ctx context.Context, prize lottery.Prize) (lottery.Prize, error) {
	if prize.CouponTemplateID == nil || *prize.CouponTemplateID < 1 {
		return prize, app.BadRequest("LOTTERY_INVALID_COUPON", "请选择有效优惠券模板")
	}
	template, err := coupon.ReadTemplate(ctx, r.client, *prize.CouponTemplateID, false)
	if err != nil {
		return prize, err
	}
	if err = template.Validate(); err != nil {
		return prize, err
	}
	if prize.Enabled && !prize.DisplayOnly && (!template.Enabled || template.MaxIssues > 0 && template.IssuedCount >= template.MaxIssues) {
		return prize, app.BadRequest("LOTTERY_INVALID_COUPON", "优惠券模板已停发或达到发放上限")
	}
	prize.CouponName = template.Name
	return prize, nil
}

func (r *LotteryRewards) issueCoupon(ctx context.Context, grant lottery.RewardGrant) error {
	id := grant.Prize.CouponTemplateID
	if id == nil || *id < 1 {
		return app.BadRequest("LOTTERY_INVALID_COUPON", "请选择有效优惠券模板")
	}
	_, err := coupon.Issue(ctx, ent.TxFromContext(ctx).Client(), *id, grant.UserID, 1, "lottery", grant.Source, time.Now())
	return err
}
