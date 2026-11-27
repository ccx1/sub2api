package service

import (
	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

func (s *adminServiceImpl) minimumChargeSettlementReady() bool {
	if s == nil || (s.cfg != nil && s.cfg.RunMode == config.RunModeSimple) {
		return false
	}
	readiness, ok := s.runtimeBlocker.(interface{ ImageBillingSettlementEnabled() bool })
	return ok && readiness.ImageBillingSettlementEnabled()
}

func (s *adminServiceImpl) validateAdoptedAccountSettlement(account *Account) error {
	if account != nil && account.ProbePenaltyMinimum() > 0 && !s.minimumChargeSettlementReady() {
		return infraerrors.BadRequest("PROBE_PENALTY_UNAVAILABLE", "minimum request charge requires atomic settlement")
	}
	return nil
}
