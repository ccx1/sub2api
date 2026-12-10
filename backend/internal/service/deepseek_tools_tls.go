package service

import "github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"

func WithOpenAIGatewayTLSProfiles(profiles *TLSFingerprintProfileService) OpenAIGatewayOption {
	return func(s *OpenAIGatewayService) { s.tlsFPProfileService = profiles }
}

func (s *OpenAIGatewayService) deepseekTLSProfile(account *Account) *tlsfingerprint.Profile {
	if s.tlsFPProfileService == nil {
		if profile, err := resolveMode1TLSProfile(account); err == nil && profile != nil {
			return profile
		}
		return nil
	}
	return s.tlsFPProfileService.ResolveTLSProfile(account)
}
