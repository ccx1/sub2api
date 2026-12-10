package service

import "github.com/Wei-Shaw/sub2api/internal/config"

func ProvideBatchImagePublicService(repo BatchImageRepository, accountRepo AccountRepository, groupRepo GroupRepository, rates UserGroupRateRepository, queue BatchImageQueue, pricing *BatchImageModelPricingResolver, billing UsageBillingRepository, keys APIKeyRepository, auth APIKeyAuthCacheInvalidator, cfg *config.Config, policy *GroupUsagePolicyService) *BatchImagePublicService {
	s := NewBatchImagePublicService(repo, accountRepo, groupRepo, rates, queue, pricing, billing, keys, auth, cfg)
	s.UsagePolicy = policy
	return s
}
