package service

import (
	"context"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type chainPaymentQuote struct{ Crypto, Currency, Rate, QuotedAt string }

func chainCryptoForMethod(method string) string {
	if !payment.IsBEpusdtTradeType(method) {
		return ""
	}
	switch {
	case strings.HasPrefix(method, "usdt."):
		return "USDT"
	case strings.HasPrefix(method, "usdc."):
		return "USDC"
	case method == "tron.trx":
		return "TRX"
	case method == "ethereum.eth":
		return "ETH"
	case method == "bsc.bnb":
		return "BNB"
	case method == "ton.gram":
		return "TON"
	}
	return ""
}

func (s *PaymentService) quoteChainOrder(ctx context.Context, req *CreateOrderRequest, sel *payment.InstanceSelection, currency string) error {
	if sel == nil || sel.ProviderKey != payment.TypeBEpusdt {
		return nil
	}
	mode := strings.TrimSpace(sel.Config["rateMode"])
	if mode == "" || mode == "gateway" {
		return nil
	}
	if mode != "local" {
		return infraerrors.BadRequest("CHAIN_RATE_MODE_INVALID", "unsupported chain rate mode")
	}
	crypto := chainCryptoForMethod(req.PaymentType)
	if crypto == "" {
		return infraerrors.BadRequest("CHAIN_RATE_INVALID", "unsupported chain payment network")
	}
	rate, at, err := s.configService.QuoteChainRate(ctx, crypto, currency)
	if err != nil {
		return err
	}
	req.chainQuote = &chainPaymentQuote{Crypto: crypto, Currency: currency, Rate: rate.String(), QuotedAt: at.UTC().Format(time.RFC3339Nano)}
	return nil
}

func addChainOrderSnapshot(snapshot map[string]any, req CreateOrderRequest) {
	if q := req.chainQuote; q != nil {
		snapshot["chain_crypto"], snapshot["chain_fiat"] = q.Crypto, q.Currency
		snapshot["chain_rate"], snapshot["chain_rate_quoted_at"] = q.Rate, q.QuotedAt
		snapshot["chain_rate_mode"] = "local"
	}
}
