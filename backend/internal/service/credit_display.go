package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const SettingKeyCreditDisplay = "credit_display"

// CreditDisplaySettings 仅控制站内额度显示，不改变金额或支付币种。
type CreditDisplaySettings struct {
	Scope    string `json:"scope"`
	Mode     string `json:"mode"`
	Name     string `json:"name"`
	Symbol   string `json:"symbol"`
	Position string `json:"position"`
}

func NormalizeCreditDisplay(v CreditDisplaySettings) (CreditDisplaySettings, error) {
	v.Scope = strings.ToLower(strings.TrimSpace(v.Scope))
	if v.Scope == "" {
		v.Scope = "users"
	}
	if v.Scope != "users" && v.Scope != "all" {
		return v, fmt.Errorf("credit display scope must be users or all")
	}
	v.Mode = strings.ToLower(strings.TrimSpace(v.Mode))
	switch v.Mode {
	case "", "usd":
		v.Mode, v.Name, v.Symbol, v.Position = "usd", "美元", "$", "prefix"
	case "diamond":
		v.Mode, v.Name, v.Symbol, v.Position = "diamond", "钻石", "💎", "prefix"
	case "points":
		v.Mode, v.Name, v.Symbol, v.Position = "points", "积分", "积分", "suffix"
	case "custom":
		if strings.ContainsFunc(v.Name+v.Symbol, unicode.IsControl) {
			return v, fmt.Errorf("custom credit name and symbol must not contain control characters")
		}
		v.Name = strings.TrimSpace(v.Name)
		v.Symbol = strings.TrimSpace(v.Symbol)
		v.Position = strings.ToLower(strings.TrimSpace(v.Position))
		if !validCreditDisplayText(v.Name, 32) || !validCreditDisplayText(v.Symbol, 16) {
			return v, fmt.Errorf("custom credit name and symbol are required, limited to 32 and 16 characters, without control characters")
		}
		if v.Position != "prefix" && v.Position != "suffix" {
			return v, fmt.Errorf("credit display position must be prefix or suffix")
		}
		return v, nil
	default:
		return v, fmt.Errorf("credit display mode must be usd, diamond, points or custom")
	}
	return v, nil
}

func validCreditDisplayText(value string, limit int) bool {
	return value != "" && utf8.ValidString(value) && utf8.RuneCountInString(value) <= limit &&
		!strings.ContainsFunc(value, unicode.IsControl)
}

func parseCreditDisplay(raw string) CreditDisplaySettings {
	var value CreditDisplaySettings
	if json.Unmarshal([]byte(raw), &value) == nil {
		if normalized, err := NormalizeCreditDisplay(value); err == nil {
			return normalized
		}
	}
	value, _ = NormalizeCreditDisplay(CreditDisplaySettings{})
	return value
}

func readCreditDisplay(ctx context.Context, repo SettingRepository) CreditDisplaySettings {
	if repo != nil {
		if raw, err := repo.GetValue(ctx, SettingKeyCreditDisplay); err == nil {
			return parseCreditDisplay(raw)
		}
	}
	return parseCreditDisplay("")
}

func (v CreditDisplaySettings) FormatNumber(number, locale string) string {
	v, err := NormalizeCreditDisplay(v)
	if err != nil {
		v = parseCreditDisplay("")
	}
	symbol := v.Symbol
	if v.Mode == "points" && !strings.HasPrefix(strings.ToLower(locale), "zh") {
		symbol = "Points"
	}
	if v.Position == "suffix" {
		return number + " " + symbol
	}
	if strings.HasPrefix(number, "-") || strings.HasPrefix(number, "+") {
		return number[:1] + symbol + number[1:]
	}
	return symbol + number
}

func (s *SettingService) GetCreditDisplay(ctx context.Context) CreditDisplaySettings {
	if s == nil {
		return parseCreditDisplay("")
	}
	return readCreditDisplay(ctx, s.settingRepo)
}
