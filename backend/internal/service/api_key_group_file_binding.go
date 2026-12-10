package service

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

// 只识别当前用户已登记的文件；原生平台的未知 ID 保持原有出站语义。
func (s *GatewayService) apiKeyGroupFileOwner(ctx context.Context) (int64, error) {
	ids, _ := ctx.Value(apiKeyRequestFilesKey{}).([]string)
	if id, ok := ctx.Value(deepseekGroupFileKey{}).(string); ok {
		ids = []string{id}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	store, configured := s.cache.(DeepseekFileStore)
	if !configured {
		return 0, nil
	}
	userID, _ := ctx.Value(ctxkey.UserID).(int64)
	if userID <= 0 {
		return 0, errDeepseekFileNotFound
	}
	files, err := store.LookupDeepseekFiles(ctx, userID, ids)
	if err != nil {
		return 0, errDeepseekFileStore.WithCause(err)
	}
	for _, id := range ids {
		if _, known := files[id]; !known {
			continue
		}
		// 一旦发现本地登记项，整个集合必须属于同一账号及 origin。
		binding, err := lookupDeepseekFileBinding(ctx, s.cache, userID, ids)
		if err != nil {
			return 0, err
		}
		return binding.accountID, nil
	}
	return 0, nil
}
