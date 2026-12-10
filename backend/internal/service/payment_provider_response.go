package service

import dbent "github.com/Wei-Shaw/sub2api/ent"

// ProviderInstanceForResponse uses the same secret filtering for reads and writes.
func (s *PaymentConfigService) ProviderInstanceForResponse(inst *dbent.PaymentProviderInstance) (*ProviderInstanceResponse, error) {
	if inst == nil {
		return nil, nil
	}
	config, err := s.decryptAndMaskConfig(inst.ProviderKey, inst.Config)
	if err != nil {
		return nil, err
	}
	refundEnabled, allowUserRefund := inst.RefundEnabled, inst.AllowUserRefund
	if isUIDPayment(inst.ProviderKey) {
		refundEnabled, allowUserRefund = false, false
	}
	return &ProviderInstanceResponse{
		ID: inst.ID, ProviderKey: inst.ProviderKey, Name: inst.Name, Config: config,
		FeeRate: inst.FeeRate, MethodFeeRates: inst.MethodFeeRates,
		SupportedTypes: splitTypes(inst.SupportedTypes), Limits: inst.Limits,
		Enabled: inst.Enabled, RefundEnabled: refundEnabled, AllowUserRefund: allowUserRefund,
		SortOrder: inst.SortOrder, PaymentMode: inst.PaymentMode,
	}, nil
}
