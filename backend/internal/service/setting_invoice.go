package service

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

const SettingKeyInvoice = "invoice_settings"

func invoiceEnabled(raw string) bool {
	cfg, err := parseInvoiceSettings(raw)
	return err == nil && cfg.Enabled
}

type InvoiceSettings struct {
	Enabled      bool    `json:"enabled"`
	Instructions string  `json:"instructions"`
	Threshold    float64 `json:"threshold"`
	FixedFee     float64 `json:"fixed_fee"`
	Percent      float64 `json:"percent"`
}

func validInvoiceNumber(n, max float64, precision int32) bool {
	return n >= 0 && n <= max && !math.IsNaN(n) && decimal.NewFromFloat(n).Exponent() >= -precision
}

func (r InvoiceSettings) validate() error {
	if !validInvoiceNumber(r.Threshold, 1e10, 2) || r.Threshold == 0 ||
		!validInvoiceNumber(r.FixedFee, 1e10, 8) || !validInvoiceNumber(r.Percent, 100, 4) ||
		utf8.RuneCountInString(r.Instructions) > 4000 || strings.ContainsRune(r.Instructions, 0) {
		return infraerrors.BadRequest("INVOICE_SETTINGS_INVALID", "请检查分档金额、固定费用、费率和开票说明")
	}
	return nil
}

func (r InvoiceSettings) fee(paid, base decimal.Decimal) decimal.Decimal {
	if paid.LessThan(decimal.NewFromFloat(r.Threshold)) {
		return decimal.NewFromFloat(r.FixedFee)
	}
	return base.Mul(decimal.NewFromFloat(r.Percent)).Shift(-2).Round(8)
}

func parseInvoiceSettings(raw string) (InvoiceSettings, error) {
	if raw == "" {
		return InvoiceSettings{Threshold: 1000}, nil
	}
	var cfg InvoiceSettings
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return InvoiceSettings{}, err
	}
	if err := cfg.validate(); err != nil {
		return InvoiceSettings{}, err
	}
	return cfg, nil
}

func (s *SettingService) InvoiceSettings(ctx context.Context) (InvoiceSettings, error) {
	if s == nil || s.settingRepo == nil {
		return InvoiceSettings{}, ErrInvoiceDisabled
	}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyInvoice)
	if err != nil && !errors.Is(err, ErrSettingNotFound) {
		return InvoiceSettings{}, err
	}
	return parseInvoiceSettings(raw)
}

func (s *SettingService) SaveInvoiceSettings(ctx context.Context, cfg InvoiceSettings) (InvoiceSettings, error) {
	cfg.Instructions = strings.TrimSpace(cfg.Instructions)
	if err := cfg.validate(); err != nil {
		return InvoiceSettings{}, err
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return InvoiceSettings{}, err
	}
	if err = s.settingRepo.Set(ctx, SettingKeyInvoice, string(raw)); err != nil {
		return InvoiceSettings{}, err
	}
	if s.onUpdate != nil {
		s.onUpdate()
	}
	return cfg, nil
}
