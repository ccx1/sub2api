package service

import "context"

// Live 接管普通槽位时必须沿用独享的账号无限并发语义，并在握手前终检权益。
func (s *OpenAIGatewayService) prepareExclusiveLiveAccount(ctx context.Context, account *Account) (*Account, error) {
	if !ExclusiveAccountSelected(account) && !exclusivePrivateContext(ctx) {
		return account, nil
	}
	latest, denied, _ := s.ProfitControlVetoLatest(ctx, account)
	if denied || latest == nil {
		return nil, ErrNoAvailableAccounts
	}
	copy := *latest
	copy.Concurrency = 0
	return &copy, nil
}
