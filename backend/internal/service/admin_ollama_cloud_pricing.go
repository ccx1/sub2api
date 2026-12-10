package service

import "maps"

func ollamaPricingPatchRelevant(input *BulkUpdateAccountsInput) bool {
	_, mapping := input.Credentials["model_mapping"]
	_, allowed := input.Extra[OllamaCloudAllowedModelsExtraKey]
	return mapping || allowed || input.Status == StatusActive || (input.Schedulable != nil && *input.Schedulable)
}

func (s *adminServiceImpl) validateOllamaPricingPatch(account *Account, input *BulkUpdateAccountsInput) error {
	if account == nil {
		return ErrAccountNotFound
	}
	if !account.IsOllamaCloud() {
		return nil
	}
	candidate := *account
	candidate.Extra = make(map[string]any, len(account.Extra)+len(input.Extra))
	maps.Copy(candidate.Extra, account.Extra)
	maps.Copy(candidate.Extra, input.Extra)
	candidate.Credentials = make(map[string]any, len(account.Credentials)+len(input.Credentials))
	maps.Copy(candidate.Credentials, account.Credentials)
	maps.Copy(candidate.Credentials, input.Credentials)
	if input.Schedulable != nil {
		candidate.Schedulable = *input.Schedulable
	}
	if input.Status != "" {
		candidate.Status = input.Status
	}
	_, mapping := input.Credentials["model_mapping"]
	_, allowed := input.Extra[OllamaCloudAllowedModelsExtraKey]
	if mapping || allowed || (!ollamaCloudSchedulableBySave(account) && ollamaCloudSchedulableBySave(&candidate)) {
		return validateOllamaCloudAccountModelPricingGate(s.ollamaCloudAccountPricing(), &candidate)
	}
	return nil
}

func (s *adminServiceImpl) ollamaCloudAccountPricing() accountModelPricingLookup {
	if s == nil || s.billingService == nil {
		return nil
	}
	return s.billingService
}
