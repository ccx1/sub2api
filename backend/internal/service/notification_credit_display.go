package service

import "context"

func (s *NotificationEmailService) populateCreditDisplayVariables(ctx context.Context, event, locale string, variables map[string]string) {
	if event != NotificationEmailEventBalanceLow && event != NotificationEmailEventBalanceRechargeSuccess {
		return
	}
	var repo SettingRepository
	if s != nil {
		repo = s.settingRepo
	}
	display := readCreditDisplay(ctx, repo)
	for _, key := range []string{"current_balance", "threshold", "recharge_amount"} {
		if number, ok := variables[key]; ok {
			variables[key+"_display"] = display.FormatNumber(number, locale)
		}
	}
}
