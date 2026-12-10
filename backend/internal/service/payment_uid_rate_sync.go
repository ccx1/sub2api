package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

func (s *PaymentConfigService) SyncUIDRate(ctx context.Context, currency string) ([]UIDRatePolicyView, error) {
	if err := s.syncRate(ctx, "", currency); err != nil {
		return nil, err
	}
	return s.UIDRatePolicies(ctx)
}

func (s *PaymentConfigService) SyncChainRate(ctx context.Context, crypto, currency string) ([]UIDRatePolicyView, error) {
	crypto, err := normalizeChainRateCrypto(crypto)
	if err != nil {
		return nil, err
	}
	if err := s.syncRate(ctx, crypto, currency); err != nil {
		return nil, err
	}
	return s.ChainRatePolicies(ctx, crypto)
}

func (s *PaymentConfigService) syncRate(ctx context.Context, crypto, currency string) error {
	currency, err := uidRateCurrency(currency)
	if err != nil {
		return err
	}
	current, exists, err := s.readRate(ctx, crypto, currency)
	if err != nil {
		return err
	}
	if crypto != "" && !exists {
		return infraerrors.BadRequest("CHAIN_RATE_UNCONFIGURED", "save a chain rate policy before synchronization")
	}
	if current.Policy.Source == "manual" {
		return nil
	}
	base, fetchErr := fetchUIDRate(ctx, current.Policy)
	if err := ctx.Err(); err != nil {
		return err
	}
	err = s.changeRate(ctx, crypto, currency, func(latest uidRateRecord) (uidRateRecord, error) {
		if latest.Revision != current.Revision || latest.Policy != current.Policy {
			return latest, infraerrors.Conflict("UID_RATE_CHANGED", "exchange rate policy changed during synchronization; retry")
		}
		latest.Revision++
		latest.AttemptedAt = time.Now().UTC()
		if fetchErr != nil {
			latest.SyncError = "UID_RATE_SYNC_FAILED"
			return latest, nil
		}
		latest.BaseRate, latest.QuotedAt, latest.SyncError = base.String(), time.Now().UTC(), ""
		if _, err := uidRateEffective(latest, time.Now()); err != nil {
			latest.SyncError = "UID_RATE_ADJUSTMENT_INVALID"
		}
		return latest, nil
	})
	if err != nil {
		return err
	}
	if fetchErr != nil {
		return fetchErr
	}
	updated, _, err := s.readRate(ctx, crypto, currency)
	if err != nil {
		return err
	}
	_, err = uidRateEffective(updated, time.Now())
	return err
}

func coinGeckoRateID(crypto string) (string, error) {
	if crypto == "" {
		crypto = "USDT"
	}
	ids := map[string]string{"USDT": "tether", "USDC": "usd-coin", "TRX": "tron", "ETH": "ethereum", "BNB": "binancecoin", "TON": "the-open-network"}
	if id := ids[crypto]; id != "" {
		return id, nil
	}
	return "", infraerrors.BadRequest("CHAIN_RATE_INVALID", "unsupported chain payment cryptocurrency")
}

func uidRateURL(policy UIDRatePolicy) (string, error) {
	if _, err := uidRateCurrency(policy.Currency); err != nil {
		return "", err
	}
	query := url.Values{}
	switch policy.Source {
	case "coingecko":
		id, err := coinGeckoRateID(policy.Crypto)
		if err != nil {
			return "", err
		}
		query.Set("ids", id)
		query.Set("vs_currencies", strings.ToLower(policy.Currency))
		query.Set("precision", "full")
		return "https://api.coingecko.com/api/v3/simple/price?" + query.Encode(), nil
	case "binance_c2c":
		if policy.Crypto != "" && policy.Crypto != "USDT" {
			return "", infraerrors.BadRequest("CHAIN_RATE_INVALID", "Binance C2C rate source only supports USDT")
		}
		if policy.TradeType != "BUY" && policy.TradeType != "SELL" {
			return "", infraerrors.BadRequest("UID_RATE_INVALID", "trade type must be BUY or SELL")
		}
		query.Set("asset", "USDT")
		query.Set("fiat", policy.Currency)
		query.Set("tradeType", policy.TradeType)
		return "https://www.binance.com/bapi/c2c/v1/public/c2c/agent/quote-price?" + query.Encode(), nil
	default:
		return "", infraerrors.BadRequest("UID_RATE_INVALID", "unsupported exchange rate source")
	}
}

func fetchUIDRate(ctx context.Context, policy UIDRatePolicy) (decimal.Decimal, error) {
	endpoint, err := uidRateURL(policy)
	if err != nil {
		return decimal.Zero, err
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return decimal.Zero, uidRateFetchError("request could not be created")
	}
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return decimal.Zero, uidRateFetchError("request timed out or was canceled")
		}
		return decimal.Zero, uidRateFetchError("connection failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return decimal.Zero, uidRateFetchError(fmt.Sprintf("HTTP status %d", resp.StatusCode))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024+1))
	if err != nil || len(raw) > 64*1024 {
		return decimal.Zero, uidRateFetchError("invalid response size")
	}
	rate, err := decodeUIDRateResponse(raw, policy)
	if err != nil {
		return decimal.Zero, uidRateFetchError("invalid price response")
	}
	return rate, nil
}

func uidRateFetchError(reason string) error {
	return infraerrors.ServiceUnavailable("UID_RATE_SYNC_FAILED", "exchange rate synchronization failed: "+reason)
}

func decodeUIDRateResponse(raw []byte, policy UIDRatePolicy) (decimal.Decimal, error) {
	var amount json.RawMessage
	if policy.Source == "coingecko" {
		id, err := coinGeckoRateID(policy.Crypto)
		if err != nil {
			return decimal.Zero, err
		}
		var payload map[string]map[string]json.RawMessage
		if err := json.Unmarshal(raw, &payload); err != nil {
			return decimal.Zero, err
		}
		amount = payload[id][strings.ToLower(policy.Currency)]
	} else {
		var payload struct {
			Code    string `json:"code"`
			Success *bool  `json:"success"`
			Data    struct {
				Asset string          `json:"asset"`
				Fiat  string          `json:"fiat"`
				Price json.RawMessage `json:"price"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil || payload.Code != "000000" || (payload.Success != nil && !*payload.Success) || payload.Data.Asset != "USDT" || payload.Data.Fiat != policy.Currency {
			return decimal.Zero, uidRateFetchError("invalid price response")
		}
		amount = payload.Data.Price
	}
	value := string(amount)
	if len(amount) > 0 && amount[0] == '"' {
		if err := json.Unmarshal(amount, &value); err != nil {
			return decimal.Zero, err
		}
	}
	return parseUIDRateDecimal(value, true)
}
