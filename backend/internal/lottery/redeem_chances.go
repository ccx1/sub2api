package lottery

import "context"

// ValidateRedeemChances 在调用方已持有用户锁的事务中校验兑换后次数。
// 非锁读取配置，避免与抽奖的配置锁、用户锁顺序相反；暂停活动仍允许储存次数。
func (s *Service) ValidateRedeemChances(ctx context.Context, userID, count int64) error {
	if count < 1 || count > 10000 {
		return invalid("兑换次数须为 1–10000 的整数")
	}
	cfg, err := s.loadConfig(ctx, false)
	if err != nil {
		return err
	}
	a, err := s.account(ctx, userID, false)
	if err != nil {
		return err
	}
	_, err = s.purchaseSummary(ctx, userID, *cfg, a, int(count))
	return err
}
