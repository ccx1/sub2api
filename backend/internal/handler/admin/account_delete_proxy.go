package admin

import (
	"context"
	"encoding/json"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 随机代理只取已记录的实际出口，不重新分配，也不删除整个候选池。
func accountDeletionProxyID(account *service.Account) int64 {
	if account == nil {
		return 0
	}
	if !account.IsRandomProxy() {
		if account.ProxyID != nil && *account.ProxyID > 0 {
			return *account.ProxyID
		}
		return 0
	}
	encoded, err := json.Marshal(account.Extra[service.RandomProxyLastUsedExtraKey])
	if err != nil {
		return 0
	}
	var usage service.RandomProxyUsage
	if err := json.Unmarshal(encoded, &usage); err != nil || usage.ProxyID == nil || *usage.ProxyID <= 0 {
		return 0
	}
	return *usage.ProxyID
}

func (h *AccountHandler) cleanupDeletedAccountProxies(ctx context.Context, accounts []*service.Account) *service.ProxyBatchDeleteResult {
	ids := make([]int64, 0, len(accounts))
	for _, account := range accounts {
		ids = append(ids, accountDeletionProxyID(account))
	}
	ids = normalizeInt64IDList(ids)
	if len(ids) == 0 {
		return &service.ProxyBatchDeleteResult{}
	}
	result, err := h.adminService.BatchDeleteProxies(ctx, ids)
	if err == nil {
		return result
	}
	// 账号已经删除；清理失败单独返回，避免客户端把账号删除当作失败重试。
	result = &service.ProxyBatchDeleteResult{}
	for _, id := range ids {
		result.Skipped = append(result.Skipped, service.ProxyBatchDeleteSkipped{ID: id, Reason: err.Error()})
	}
	return result
}
