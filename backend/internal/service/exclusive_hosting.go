package service

import (
	"context"
	"slices"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type ExclusiveHostingService struct {
	repo   ExclusiveHostingRepository
	redeem *RedeemService
	auth   APIKeyAuthCacheInvalidator
}

func NewExclusiveHostingService(repo ExclusiveHostingRepository, redeem *RedeemService, auth APIKeyAuthCacheInvalidator) *ExclusiveHostingService {
	return &ExclusiveHostingService{repo: repo, redeem: redeem, auth: auth}
}
func (s *ExclusiveHostingService) Settings(ctx context.Context) (*ExclusiveHostingSettings, error) {
	return s.repo.Settings(ctx)
}
func (s *ExclusiveHostingService) SaveSettings(ctx context.Context, in ExclusiveHostingSettings) error {
	for platform, tiers := range in.QualityRuleIDs {
		if !exclusivePlatform(platform) {
			return exclusiveInputError("不支持的平台")
		}
		for _, id := range tiers {
			if id <= 0 {
				return exclusiveInputError("质检规则必须为正整数")
			}
		}
	}
	return s.repo.SaveSettings(ctx, in)
}
func exclusivePlatform(platform string) bool {
	return sharedPlatformSupported(platform)
}
func exclusiveInputError(message string) error {
	return infraerrors.BadRequest("EXCLUSIVE_INVALID", message)
}
func (s *ExclusiveHostingService) requireEnabled(ctx context.Context) error {
	cfg, err := s.repo.Settings(ctx)
	if err != nil {
		return err
	}
	if !cfg.Enabled {
		return infraerrors.NotFound("EXCLUSIVE_DISABLED", "独享托管尚未开放")
	}
	return nil
}
func (s *ExclusiveHostingService) Generate(ctx context.Context, adminID int64, in ExclusiveGenerateInput) ([]ExclusiveCode, error) {
	if in.Count < 1 || in.Count > 1000 || in.MaxActivations < 1 || in.MaxActivations > 1000 || in.ValidityDays < 1 || in.ValidityDays > 36500 || !exclusivePlatform(in.Platform) || len(in.Notes) > 2000 {
		return nil, exclusiveInputError("独享码规格无效")
	}
	normalized := []string{}
	for _, tier := range in.Tiers {
		value, err := NormalizeSharedPoolTierOverride(in.Platform, AccountTypeOAuth, tier)
		if err != nil {
			return nil, err
		}
		if value == "" {
			return nil, exclusiveInputError("订阅档位不可为空")
		}
		if !slices.Contains(normalized, value) {
			normalized = append(normalized, value)
		}
	}
	in.Tiers = normalized
	return s.repo.GenerateCodes(ctx, adminID, in)
}
func (s *ExclusiveHostingService) ListCodes(ctx context.Context, in ExclusiveCodeFilter) (*ExclusiveCodePage, error) {
	if in.Platform != "" && !exclusivePlatform(in.Platform) {
		return nil, exclusiveInputError("不支持的平台")
	}
	return s.repo.ListCodes(ctx, in)
}
func (s *ExclusiveHostingService) Preview(ctx context.Context, userID int64, code string) (*ExclusiveCode, error) {
	if err := s.requireEnabled(ctx); err != nil {
		return nil, err
	}
	if s.redeem != nil {
		if err := s.redeem.checkRedeemRateLimit(ctx, userID); err != nil {
			return nil, err
		}
	}
	result, err := s.repo.PreviewCode(ctx, userID, strings.TrimSpace(code))
	if err != nil && s.redeem != nil {
		s.redeem.incrementRedeemErrorCount(ctx, userID)
	}
	return result, err
}
func (s *ExclusiveHostingService) Activate(ctx context.Context, userID, accountID int64, code, key string) (*ExclusiveActivationResult, error) {
	if err := s.requireEnabled(ctx); err != nil {
		return nil, err
	}
	code, key = strings.TrimSpace(code), strings.TrimSpace(key)
	if key == "" || len(key) > 128 || userID <= 0 || accountID <= 0 {
		return nil, exclusiveInputError("请提供有效账号和 Idempotency-Key")
	}
	if s.redeem != nil {
		if err := s.redeem.checkRedeemRateLimit(ctx, userID); err != nil {
			return nil, err
		}
		if !s.redeem.acquireRedeemLock(ctx, code) {
			return nil, ErrRedeemCodeLocked
		}
		defer s.redeem.releaseRedeemLock(ctx, code)
	}
	result, err := s.repo.Activate(ctx, ExclusiveActivationInput{UserID: userID, AccountID: accountID, Code: code, IdempotencyKey: key})
	if err == nil && s.auth != nil {
		s.auth.InvalidateAuthCacheByUserID(ctx, userID)
	}
	if err != nil && s.redeem != nil {
		reason := infraerrors.Reason(err)
		if reason == "EXCLUSIVE_CODE_NOT_FOUND" || reason == "EXCLUSIVE_CODE_BOUND" {
			s.redeem.incrementRedeemErrorCount(ctx, userID)
		}
	}
	return result, err
}
func (s *ExclusiveHostingService) Adjust(ctx context.Context, adminID, codeID int64, in ExclusiveCodeAdjustment) (*ExclusiveCode, error) {
	if strings.TrimSpace(in.Reason) == "" {
		return nil, exclusiveInputError("调整原因不能为空")
	}
	return s.repo.AdjustCode(ctx, adminID, codeID, in)
}
func (s *ExclusiveHostingService) ListActivations(ctx context.Context, codeID int64, page, size int) (*ExclusiveActivationPage, error) {
	return s.repo.ListActivations(ctx, codeID, page, size)
}
func (s *ExclusiveHostingService) Revoke(ctx context.Context, adminID, eventID int64, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return exclusiveInputError("撤销原因不能为空")
	}
	return s.repo.Revoke(ctx, adminID, eventID, reason)
}
func (s *ExclusiveHostingService) SetIdentity(ctx context.Context, adminID, accountID int64, in ExclusiveIdentityInput) error {
	if strings.TrimSpace(in.Reason) == "" {
		return exclusiveInputError("设置身份必须填写原因")
	}
	return s.repo.SetIdentity(ctx, adminID, accountID, in)
}
func (s *ExclusiveHostingService) Groups(ctx context.Context, userID int64) ([]ExclusiveUserGroup, error) {
	return s.repo.Groups(ctx, userID)
}
func (s *ExclusiveHostingService) AccountState(ctx context.Context, accountID int64) (*ExclusiveAccountState, error) {
	return s.repo.ExclusiveAccountState(ctx, accountID)
}
func (s *ExclusiveHostingService) FinalizeExpired(ctx context.Context, limit int) (int, error) {
	return s.repo.FinalizeExpired(ctx, limit)
}
func (s *ExclusiveHostingService) GetState(ctx context.Context, accountID int64) (*ExclusiveAccountState, error) {
	return s.repo.ExclusiveAccountState(ctx, accountID)
}
func (s *ExclusiveHostingService) SetMode(ctx context.Context, userID, accountID int64, enabled bool) error {
	if enabled {
		if err := s.requireEnabled(ctx); err != nil {
			return err
		}
	}
	return s.repo.SetMode(ctx, userID, accountID, enabled)
}
