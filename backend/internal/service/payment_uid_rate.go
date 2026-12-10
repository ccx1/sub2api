package service

import (
	"context"
	"regexp"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

const uidRateMaxAge = 3 * time.Hour

var uidRateCurrencies = []string{"CNY", "USD", "EUR", "GBP", "JPY"}
var chainRateCryptos = []string{"USDT", "USDC", "TRX", "ETH", "BNB", "TON"}
var uidRateDecimalPattern = regexp.MustCompile(`^[+-]?[0-9]{1,12}(\.[0-9]{1,12})?$`)

type UIDRatePolicy struct {
	Crypto     string `json:"crypto,omitempty"`
	Currency   string `json:"currency"`
	Source     string `json:"source"`
	FixedRate  string `json:"fixed_rate"`
	Adjustment string `json:"adjustment"`
	TradeType  string `json:"trade_type"`
}

type UIDRatePolicyView struct {
	UIDRatePolicy
	BaseRate      string `json:"base_rate"`
	EffectiveRate string `json:"effective_rate"`
	QuotedAt      string `json:"quoted_at"`
	Error         string `json:"error"`
}

type uidRateRecord struct {
	Policy      UIDRatePolicy `json:"policy"`
	BaseRate    string        `json:"base_rate"`
	QuotedAt    time.Time     `json:"quoted_at"`
	AttemptedAt time.Time     `json:"attempted_at,omitempty"`
	Revision    uint64        `json:"revision"`
	SyncError   string        `json:"sync_error,omitempty"`
}

func uidRateCurrency(currency string) (string, error) {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	for _, allowed := range uidRateCurrencies {
		if currency == allowed {
			return currency, nil
		}
	}
	return "", infraerrors.BadRequest("UID_RATE_INVALID", "unsupported UID payment currency")
}

func normalizeChainRateCrypto(crypto string) (string, error) {
	crypto = strings.ToUpper(strings.TrimSpace(crypto))
	for _, allowed := range chainRateCryptos {
		if crypto == allowed {
			return crypto, nil
		}
	}
	return "", infraerrors.BadRequest("CHAIN_RATE_INVALID", "unsupported chain payment cryptocurrency")
}

func parseUIDRateDecimal(raw string, positive bool) (decimal.Decimal, error) {
	raw = strings.TrimSpace(raw)
	if !uidRateDecimalPattern.MatchString(raw) {
		return decimal.Zero, infraerrors.BadRequest("UID_RATE_INVALID", "rate must be a finite decimal with at most 12 decimal places")
	}
	value, err := decimal.NewFromString(raw)
	if err != nil || value.Abs().GreaterThan(decimal.NewFromInt(1_000_000_000)) || (positive && !value.IsPositive()) {
		return decimal.Zero, infraerrors.BadRequest("UID_RATE_INVALID", "rate is outside the supported range")
	}
	return value, nil
}

func normalizeUIDRatePolicy(policy UIDRatePolicy) (UIDRatePolicy, error) {
	var err error
	policy.Currency, err = uidRateCurrency(policy.Currency)
	if err != nil {
		return policy, err
	}
	policy.Crypto = strings.ToUpper(strings.TrimSpace(policy.Crypto))
	if policy.Crypto != "" {
		if _, err := normalizeChainRateCrypto(policy.Crypto); err != nil {
			return policy, err
		}
	}
	policy.Source = strings.TrimSpace(policy.Source)
	policy.TradeType = strings.ToUpper(strings.TrimSpace(policy.TradeType))
	if policy.TradeType == "" {
		policy.TradeType = "SELL"
	}
	if policy.TradeType != "BUY" && policy.TradeType != "SELL" {
		return policy, infraerrors.BadRequest("UID_RATE_INVALID", "trade type must be BUY or SELL")
	}
	if policy.Source == "manual" {
		rate, err := parseUIDRateDecimal(policy.FixedRate, true)
		policy.FixedRate, policy.Adjustment = rate.String(), "0"
		return policy, err
	}
	if policy.Source != "coingecko" && policy.Source != "binance_c2c" {
		return policy, infraerrors.BadRequest("UID_RATE_INVALID", "unsupported UID exchange rate source")
	}
	if policy.Crypto != "" && policy.Source == "binance_c2c" && policy.Crypto != "USDT" {
		return policy, infraerrors.BadRequest("CHAIN_RATE_INVALID", "Binance C2C rate source only supports USDT")
	}
	if strings.TrimSpace(policy.Adjustment) == "" {
		policy.Adjustment = "0"
	}
	adjustment, err := parseUIDRateDecimal(policy.Adjustment, false)
	policy.FixedRate, policy.Adjustment = "", adjustment.String()
	return policy, err
}

func defaultUIDRateRecord(currency string) uidRateRecord {
	return uidRateRecord{Policy: UIDRatePolicy{Currency: currency, Source: "manual", Adjustment: "0", TradeType: "SELL"}}
}

func uidRateEffective(record uidRateRecord, now time.Time) (decimal.Decimal, error) {
	if record.Policy.Source == "manual" {
		return parseUIDRateDecimal(record.Policy.FixedRate, true)
	}
	if record.QuotedAt.IsZero() || record.QuotedAt.After(now.Add(time.Minute)) || now.Sub(record.QuotedAt) > uidRateMaxAge {
		return decimal.Zero, infraerrors.ServiceUnavailable("UID_RATE_UNAVAILABLE", "UID exchange rate is missing or stale; synchronize the selected source")
	}
	base, err := parseUIDRateDecimal(record.BaseRate, true)
	if err != nil {
		return decimal.Zero, err
	}
	adjustment, err := parseUIDRateDecimal(record.Policy.Adjustment, false)
	if err != nil {
		return decimal.Zero, err
	}
	rate := base.Add(adjustment)
	if !rate.IsPositive() {
		return decimal.Zero, infraerrors.ServiceUnavailable("UID_RATE_UNAVAILABLE", "adjusted exchange rate must be positive")
	}
	return rate, nil
}

func (s *PaymentConfigService) UIDRatePolicies(ctx context.Context) ([]UIDRatePolicyView, error) {
	views := make([]UIDRatePolicyView, 0, len(uidRateCurrencies))
	for _, currency := range uidRateCurrencies {
		record, err := s.readUIDRate(ctx, currency)
		if err != nil {
			return nil, err
		}
		view := UIDRatePolicyView{UIDRatePolicy: record.Policy, BaseRate: record.BaseRate, Error: record.SyncError}
		if !record.QuotedAt.IsZero() {
			view.QuotedAt = record.QuotedAt.UTC().Format(time.RFC3339Nano)
		}
		if rate, err := uidRateEffective(record, time.Now()); err == nil {
			view.EffectiveRate = rate.String()
		} else if view.Error == "" {
			view.Error = "UID_RATE_UNAVAILABLE"
		}
		views = append(views, view)
	}
	return views, nil
}

func (s *PaymentConfigService) SaveUIDRatePolicy(ctx context.Context, policy UIDRatePolicy) error {
	if policy.Crypto != "" {
		return infraerrors.BadRequest("UID_RATE_INVALID", "UID policies do not accept a cryptocurrency; use chain rate policies")
	}
	policy, err := normalizeUIDRatePolicy(policy)
	if err != nil {
		return err
	}
	return s.saveRatePolicy(ctx, policy)
}

func (s *PaymentConfigService) saveRatePolicy(ctx context.Context, policy UIDRatePolicy) error {
	return s.changeRate(ctx, policy.Crypto, policy.Currency, func(current uidRateRecord) (uidRateRecord, error) {
		if current.Policy.Source != policy.Source || current.Policy.TradeType != policy.TradeType {
			current.BaseRate, current.QuotedAt = "", time.Time{}
			current.AttemptedAt = time.Time{}
		}
		current.Policy, current.SyncError = policy, ""
		current.Revision++
		if policy.Source == "manual" {
			current.BaseRate, current.QuotedAt = policy.FixedRate, time.Now().UTC()
		} else if current.BaseRate != "" {
			base, baseErr := parseUIDRateDecimal(current.BaseRate, true)
			adjustment, _ := parseUIDRateDecimal(policy.Adjustment, false)
			if baseErr != nil || !base.Add(adjustment).IsPositive() {
				return current, infraerrors.BadRequest("UID_RATE_INVALID", "adjusted exchange rate must be positive")
			}
		}
		return current, nil
	})
}

func (s *PaymentConfigService) QuoteUIDRate(ctx context.Context, currency string) (decimal.Decimal, time.Time, error) {
	currency, err := uidRateCurrency(currency)
	if err != nil {
		return decimal.Zero, time.Time{}, err
	}
	record, err := s.readUIDRate(ctx, currency)
	if err != nil {
		return decimal.Zero, time.Time{}, err
	}
	rate, err := uidRateEffective(record, time.Now())
	if err != nil {
		return decimal.Zero, time.Time{}, infraerrors.ServiceUnavailable("UID_RATE_UNAVAILABLE", "UID exchange rate is missing, invalid or stale")
	}
	return rate, record.QuotedAt, nil
}

func (s *PaymentConfigService) ChainRatePolicies(ctx context.Context, crypto string) ([]UIDRatePolicyView, error) {
	crypto, err := normalizeChainRateCrypto(crypto)
	if err != nil {
		return nil, err
	}
	views := make([]UIDRatePolicyView, 0, len(uidRateCurrencies))
	for _, currency := range uidRateCurrencies {
		record, exists, err := s.readRate(ctx, crypto, currency)
		if err != nil {
			return nil, err
		}
		view := UIDRatePolicyView{UIDRatePolicy: record.Policy, Error: record.SyncError}
		if !exists {
			view.UIDRatePolicy = UIDRatePolicy{Crypto: crypto, Currency: currency, Source: "coingecko", Adjustment: "0", TradeType: "SELL"}
			view.Error = "CHAIN_RATE_UNCONFIGURED"
		} else {
			view.BaseRate = record.BaseRate
			if !record.QuotedAt.IsZero() {
				view.QuotedAt = record.QuotedAt.UTC().Format(time.RFC3339Nano)
			}
			if rate, rateErr := uidRateEffective(record, time.Now()); rateErr == nil {
				view.EffectiveRate = rate.String()
			} else if view.Error == "" {
				view.Error = "CHAIN_RATE_UNAVAILABLE"
			}
		}
		views = append(views, view)
	}
	return views, nil
}

func (s *PaymentConfigService) SaveChainRatePolicy(ctx context.Context, policy UIDRatePolicy) error {
	crypto, err := normalizeChainRateCrypto(policy.Crypto)
	if err != nil {
		return err
	}
	policy.Crypto = crypto
	policy, err = normalizeUIDRatePolicy(policy)
	if err != nil {
		return err
	}
	return s.saveRatePolicy(ctx, policy)
}

func (s *PaymentConfigService) QuoteChainRate(ctx context.Context, crypto, currency string) (decimal.Decimal, time.Time, error) {
	crypto, err := normalizeChainRateCrypto(crypto)
	if err != nil {
		return decimal.Zero, time.Time{}, err
	}
	currency, err = uidRateCurrency(currency)
	if err != nil {
		return decimal.Zero, time.Time{}, err
	}
	record, exists, err := s.readRate(ctx, crypto, currency)
	if err != nil {
		return decimal.Zero, time.Time{}, err
	}
	if !exists {
		return decimal.Zero, time.Time{}, infraerrors.ServiceUnavailable("CHAIN_RATE_UNAVAILABLE", "configure an exchange rate for this cryptocurrency and fiat currency")
	}
	rate, err := uidRateEffective(record, time.Now())
	if err != nil {
		return decimal.Zero, time.Time{}, infraerrors.ServiceUnavailable("CHAIN_RATE_UNAVAILABLE", "chain exchange rate is missing, invalid or stale")
	}
	return rate, record.QuotedAt, nil
}
