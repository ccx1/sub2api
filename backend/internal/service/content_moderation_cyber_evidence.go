package service

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/cyberevidence"
)

type CyberPolicyEvidenceInput struct {
	Body           []byte
	Reason         string
	SessionID      string
	UpstreamStatus int
}

func (s *ContentModerationService) WithCyberEvidence(evidence *cyberevidence.Service) *ContentModerationService {
	s.cyberEvidence = evidence
	return s
}

func (s *ContentModerationService) CyberEvidence() *cyberevidence.Service {
	if s == nil {
		return nil
	}
	return s.cyberEvidence
}

// 在离开请求上下文前完成有界脱敏和加密，异步任务不携带原始正文。
func (s *ContentModerationService) PrepareCyberPolicyEvidence(ctx context.Context, input CyberPolicyEvidenceInput) cyberevidence.Prepared {
	if HasRecoveredContextPrivacy(ctx) {
		return cyberevidence.Prepared{Status: "privacy_withheld"}
	}
	if s == nil || s.cyberEvidence == nil {
		return cyberevidence.Prepared{Status: "unavailable"}
	}
	return s.cyberEvidence.PrepareWithSession(input.Body, input.Reason, input.SessionID, input.UpstreamStatus)
}
