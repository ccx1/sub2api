package service

import (
	"fmt"
	"strings"
)

type AccountImportErrorRules struct {
	Enabled bool                    `json:"enabled"`
	Rules   []TempUnschedulableRule `json:"rules"`
}

func validateAccountImportErrorRules(options *AccountImportErrorRules) error {
	if options == nil {
		return nil
	}
	if len(options.Rules) > 100 {
		return fmt.Errorf("临时冷却规则不能超过100条")
	}
	for _, rule := range options.Rules {
		if rule.ErrorCode < 400 || rule.ErrorCode > 599 || rule.DurationMinutes < 1 || rule.DurationMinutes > 1440 || len(rule.Keywords) == 0 {
			return fmt.Errorf("临时冷却规则的错误码、时长或关键词无效")
		}
		if rule.Scope != "" && rule.Scope != TempUnschedScopeAccount && rule.Scope != TempUnschedScopeModel {
			return fmt.Errorf("临时冷却范围无效")
		}
		if rule.StreamTiming != "" && rule.StreamTiming != TempUnschedStreamBefore && rule.StreamTiming != TempUnschedStreamAfter {
			return fmt.Errorf("临时冷却触发时机无效")
		}
		if rule.TriggerCount < 0 || rule.TriggerCount > 1000 || rule.TriggerWindow < 0 || rule.TriggerWindow > 10080 {
			return fmt.Errorf("临时冷却计数或窗口无效")
		}
		for _, keyword := range rule.Keywords {
			if strings.TrimSpace(keyword) == "" {
				return fmt.Errorf("临时冷却关键词不能为空")
			}
		}
	}
	return nil
}
