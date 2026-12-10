package service

import "context"

// ResolveSelectionSubscription 只读取实际分组的当前订阅，不复用降级前分组的订阅。
func (s *GatewayService) ResolveSelectionSubscription(ctx context.Context, userID int64, group *Group) (*UserSubscription, error) {
	if group == nil || !group.IsSubscriptionType() {
		return nil, nil
	}
	if s == nil || s.userSubRepo == nil || userID <= 0 || group.ID <= 0 {
		return nil, ErrSubscriptionNotFound
	}
	subscription, err := s.userSubRepo.GetActiveByUserIDAndGroupID(ctx, userID, group.ID)
	if err != nil {
		return nil, err
	}
	if subscription == nil || subscription.UserID != userID || subscription.GroupID != group.ID || !subscription.IsActive() {
		return nil, ErrSubscriptionNotFound
	}
	return subscription, nil
}
