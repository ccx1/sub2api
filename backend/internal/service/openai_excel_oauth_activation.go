package service

import (
	"context"
	"maps"
	"strings"
)

func (s *adminServiceImpl) excelGrantService() *OpenAIExcelOAuthService {
	if s.excelGrant != nil {
		return s.excelGrant
	}
	if gateway, ok := s.runtimeBlocker.(*OpenAIGatewayService); ok && gateway != nil {
		return gateway.excelGrant
	}
	return nil
}

func excelBPSManagedOptionsExtra(extra map[string]any) map[string]any {
	result := map[string]any{}
	for key, value := range extra {
		if strings.HasPrefix(key, "openai_excel_bps") && key != ExcelBPSCredentialStateExtraKey {
			result[key] = value
		}
	}
	return result
}

func (s *adminServiceImpl) prepareExcelGrantActivation(ctx context.Context, account *Account) error {
	if grant := s.excelGrantService(); grant != nil {
		return grant.PrepareActivation(ctx, account)
	}
	// 无授权存储时不能把 Codex 主凭据送往 Excel。
	if account != nil && account.Platform == PlatformOpenAI && account.Type == AccountTypeOAuth && account.Extra[excelBPSExtraKey] == true && !account.IsExcelOAuth() {
		account.Extra[ExcelBPSAuthorizationPendingKey] = true
	} else if account != nil {
		delete(account.Extra, ExcelBPSAuthorizationPendingKey)
	}
	return nil
}

func (s *adminServiceImpl) prepareExcelGrantExtraPatch(ctx context.Context, id int64, updates map[string]any) error {
	if _, changed := updates[excelBPSExtraKey]; !changed {
		return nil
	}
	account, err := s.accountRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	copy := *account
	copy.Extra = maps.Clone(account.Extra)
	if copy.Extra == nil {
		copy.Extra = map[string]any{}
	}
	maps.Copy(copy.Extra, updates)
	if err := s.prepareExcelGrantActivation(ctx, &copy); err != nil {
		return err
	}
	updates[ExcelBPSAuthorizationPendingKey] = copy.Extra[ExcelBPSAuthorizationPendingKey] == true
	return nil
}

func (s *adminServiceImpl) prepareExcelGrantBulk(ctx context.Context, ids []int64, updates AccountBulkUpdate, snapshots ...map[int64]*Account) (map[int64]bool, error) {
	_, bpsChanged := updates.Extra[excelBPSExtraKey]
	identityChanged := hasAccountImportExtra(updates.Credentials, []string{"client_id", "chatgpt_account_id", "chatgpt_user_id", "user_id", "email"})
	if !bpsChanged && !identityChanged {
		return nil, nil
	}
	result := make(map[int64]bool, len(ids))
	for _, id := range ids {
		var account *Account
		if len(snapshots) > 0 {
			account = snapshots[0][id]
		}
		if account == nil {
			var err error
			account, err = s.accountRepo.GetByID(ctx, id)
			if err != nil {
				return nil, err
			}
		}
		if account == nil {
			return nil, ErrAccountNotFound
		}
		if !bpsChanged && account.Extra[excelBPSExtraKey] != true && account.Extra[ExcelBPSAuthorizationPendingKey] != true {
			continue
		}
		copy := *account
		copy.Credentials, copy.Extra = maps.Clone(account.Credentials), maps.Clone(account.Extra)
		if copy.Credentials == nil {
			copy.Credentials = map[string]any{}
		}
		if copy.Extra == nil {
			copy.Extra = map[string]any{}
		}
		maps.Copy(copy.Credentials, updates.Credentials)
		maps.Copy(copy.Extra, updates.Extra)
		if err := s.prepareExcelGrantActivation(ctx, &copy); err != nil {
			return nil, err
		}
		result[id] = copy.Extra[ExcelBPSAuthorizationPendingKey] == true
		if !bpsChanged && account.Platform != PlatformOpenAI {
			delete(result, id)
		}
	}
	if len(result) == 0 {
		return nil, nil
	}
	return result, nil
}

func (s *adminServiceImpl) applyExcelGrantBulk(ctx context.Context, ids []int64, updates AccountBulkUpdate, pending map[int64]bool) error {
	buckets := map[int][]int64{}
	for _, id := range ids {
		key := -1
		if value, exists := pending[id]; exists {
			key = 0
			if value {
				key = 1
			}
		}
		buckets[key] = append(buckets[key], id)
	}
	for _, key := range []int{-1, 0, 1} {
		if len(buckets[key]) == 0 {
			continue
		}
		update := updates
		if key >= 0 {
			update.Extra = maps.Clone(updates.Extra)
			if update.Extra == nil {
				update.Extra = map[string]any{}
			}
			update.Extra[ExcelBPSAuthorizationPendingKey] = key == 1
		}
		if _, err := s.accountRepo.BulkUpdate(ctx, buckets[key], update); err != nil {
			return err
		}
	}
	return nil
}

func (s *SharedPoolService) prepareExcelGrantActivation(ctx context.Context, account *Account) error {
	if admin, ok := s.admin.(*adminServiceImpl); ok {
		return admin.prepareExcelGrantActivation(ctx, account)
	}
	if account.Extra[excelBPSExtraKey] == true && !account.IsExcelOAuth() {
		account.Extra[ExcelBPSAuthorizationPendingKey] = true
	}
	return nil
}
