package service

import (
	"context"
	"maps"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

func (s *adminServiceImpl) validateSIWCAccount(ctx context.Context, account *Account) error {
	raw, exists := account.Extra[OpenAISIWCEnabledKey]
	if !exists || raw == nil {
		return nil
	}
	enabled, valid := raw.(bool)
	if !valid || account.Platform != PlatformOpenAI || account.Type != AccountTypeOAuth || account.IsShadow() || account.IsOpenAIPersonalAccessToken() || account.IsOpenAIAgentIdentity() {
		return infraerrors.BadRequest("INVALID_OPENAI_SIWC", "SIWC 仅支持 OpenAI OAuth 母账号，配置必须为布尔值")
	}
	if !enabled {
		return nil
	}
	if account.IsVM2APIExecution() {
		return infraerrors.BadRequest("VM2API_EXECUTION_CONFLICT", "VM 托管不能同时开启 SIWC")
	}
	if s.openaiOAuthReauth == nil || account.ID <= 0 {
		return infraerrors.BadRequest("OPENAI_SIWC_AUTH_REQUIRED", "请先为该账号完成独立 SIWC 授权")
	}
	_, grant, err := s.openaiOAuthReauth.readSIWCGrant(ctx, account.ID)
	if err != nil {
		return err
	}
	if grant == nil {
		return infraerrors.BadRequest("OPENAI_SIWC_AUTH_REQUIRED", "请先为该账号完成独立 SIWC 授权")
	}
	if err := validateSIWCGrant(account, grant); err != nil {
		return infraerrors.BadRequest("OPENAI_SIWC_IDENTITY_MISMATCH", "SIWC 授权与当前账号身份不匹配，请重新授权")
	}
	return nil
}

func (s *adminServiceImpl) validateSIWCAccountPatch(ctx context.Context, account *Account, extra, credentials map[string]any) error {
	candidate := *account
	candidate.Extra = maps.Clone(account.Extra)
	if candidate.Extra == nil {
		candidate.Extra = map[string]any{}
	}
	maps.Copy(candidate.Extra, extra)
	if len(credentials) > 0 {
		candidate.Credentials = MergePreservingSensitiveCreds(account.Credentials, credentials)
	}
	return s.validateSIWCAccount(ctx, &candidate)
}
