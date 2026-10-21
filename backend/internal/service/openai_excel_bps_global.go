package service

import "context"

func (s *OpenAIGatewayService) excelBPSGloballyEnabled(ctx context.Context) bool {
	return s != nil && (s.settingService == nil || s.settingService.IsExcelBPSEnabled(ctx))
}
