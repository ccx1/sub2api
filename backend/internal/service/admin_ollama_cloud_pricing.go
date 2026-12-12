package service

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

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
		if err := validateOllamaCloudAccountModelPricingGate(s.ollamaCloudAccountPricing(), &candidate); err != nil {
			annotated := infraerrors.Clone(infraerrors.FromError(err))
			annotated.Message = fmt.Sprintf("账号 %q (#%d): %s", account.Name, account.ID, annotated.Message)
			return annotated.WithCause(err)
		}
	}
	return nil
}

func (s *adminServiceImpl) ollamaCloudAccountPricing() accountModelPricingLookup {
	if s == nil || s.billingService == nil {
		return nil
	}
	return s.billingService
}

func (s *adminServiceImpl) validateBulkOllamaPricingPatch(input *BulkUpdateAccountsInput, targets map[int64]*Account) error {
	var violations []error
	for _, id := range input.AccountIDs {
		if err := s.validateOllamaPricingPatch(targets[id], input); err != nil {
			violations = append(violations, err)
		}
	}
	if len(violations) == 0 {
		return nil
	}
	messages := make([]string, len(violations))
	for i, err := range violations {
		messages[i] = infraerrors.Message(err)
	}
	annotated := infraerrors.Clone(infraerrors.FromError(violations[0]))
	annotated.Message = strings.Join(messages, "；")
	return annotated.WithCause(errors.Join(violations...))
}
