package service

import (
	"context"
	"math"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var accountQuotaConfigKeys = []string{
	"quota_limit", "quota_daily_limit", "quota_weekly_limit", "quota_daily_reset_mode",
	"quota_daily_reset_hour", "quota_weekly_reset_mode", "quota_weekly_reset_day",
	"quota_weekly_reset_hour", "quota_reset_timezone", "quota_notify_daily_enabled",
	"quota_notify_daily_threshold", "quota_notify_daily_threshold_type", "quota_notify_weekly_enabled",
	"quota_notify_weekly_threshold", "quota_notify_weekly_threshold_type", "quota_notify_total_enabled",
	"quota_notify_total_threshold", "quota_notify_total_threshold_type",
}

func validateAccountQuotaConfig(extra map[string]any) error {
	for _, key := range accountQuotaConfigKeys {
		value, exists := extra[key]
		if !exists || value == nil {
			continue
		}
		if !validAccountQuotaValue(key, value) {
			return infraerrors.BadRequest("INVALID_ACCOUNT_QUOTA_CONFIG", "账号配额配置无效: "+key)
		}
	}
	return nil
}

func validAccountQuotaValue(key string, value any) bool {
	if strings.HasSuffix(key, "_enabled") {
		_, ok := value.(bool)
		return ok
	}
	if strings.HasSuffix(key, "_mode") || strings.HasSuffix(key, "_type") || key == "quota_reset_timezone" {
		text, ok := value.(string)
		if !ok {
			return false
		}
		if key == "quota_reset_timezone" {
			_, err := time.LoadLocation(text)
			return text != "" && err == nil
		}
		if strings.HasSuffix(key, "_mode") {
			return text == "rolling" || text == "fixed"
		}
		return text == "fixed" || text == "percentage"
	}
	var number float64
	switch typed := value.(type) {
	case int:
		number = float64(typed)
	case int64:
		number = float64(typed)
	case float64:
		number = typed
	default:
		return false
	}
	if math.IsNaN(number) || math.IsInf(number, 0) || number < 0 {
		return false
	}
	if strings.HasSuffix(key, "_hour") {
		return number <= 23 && number == math.Trunc(number)
	}
	if strings.HasSuffix(key, "_day") {
		return number <= 6 && number == math.Trunc(number)
	}
	return true
}

func (s *adminServiceImpl) validateBulkAccountQuota(ctx context.Context, input *BulkUpdateAccountsInput) error {
	if !hasAccountImportExtra(input.Extra, accountQuotaConfigKeys) {
		return nil
	}
	if err := validateAccountQuotaConfig(input.Extra); err != nil {
		return err
	}
	// 目标已完整展开；任何缺失或不兼容项都在首个写入前拒绝。
	for _, id := range input.AccountIDs {
		account, err := s.accountRepo.GetByID(ctx, id)
		if err != nil {
			return err
		}
		if account == nil || !account.SupportsAccountQuota() || account.IsCredentialShadow() {
			return infraerrors.BadRequest("ACCOUNT_QUOTA_TARGET_INVALID", "配额仅支持 API Key、Bedrock 和 Vertex 服务账号")
		}
	}
	return nil
}
