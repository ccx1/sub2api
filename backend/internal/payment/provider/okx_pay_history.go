package provider

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/url"
	"strconv"
	"sync"
	"time"
)

type okxReceipt struct {
	DepositID        string `json:"depId"`
	FromWithdrawalID string `json:"fromWdId"`
	Timestamp        string `json:"ts"`
	Amount           string `json:"amt"`
	Currency         string `json:"ccy"`
	State            string `json:"state"`
}

// A bounded, per-credential cache combines polling from the worker and open
// checkouts. Failed requests are cached briefly as well to respect rate limits.
type okxReceiptCache struct {
	gate  uidReceiptGate
	until time.Time
	rows  []okxReceipt
	err   error
}

var okxReceiptCaches = struct {
	sync.Mutex
	entries map[[32]byte]*okxReceiptCache
}{entries: make(map[[32]byte]*okxReceiptCache)}

func (b *OKXPay) recentReceipts(ctx context.Context) ([]okxReceipt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	key := sha256.Sum256([]byte(b.apiBase + "\x00" + b.proxyURL + "\x00" + b.apiKey + "\x00" + b.secretKey + "\x00" + b.passphrase + "\x00" + b.receiverID))
	okxReceiptCaches.Lock()
	cache := okxReceiptCaches.entries[key]
	if cache == nil {
		if len(okxReceiptCaches.entries) >= 128 {
			okxReceiptCaches.Unlock()
			return nil, fmt.Errorf("too many OKX Pay credentials loaded; restart after credential cleanup")
		}
		cache = &okxReceiptCache{gate: make(uidReceiptGate, 1)}
		okxReceiptCaches.entries[key] = cache
	}
	okxReceiptCaches.Unlock()
	if err := cache.gate.acquire(ctx); err != nil {
		return nil, err
	}
	defer cache.gate.release()
	if time.Now().Before(cache.until) {
		return cache.rows, cache.err
	}
	// Validate the credential UID on each refresh, including after key rotation.
	err := b.validateAccount(ctx)
	var rows []okxReceipt
	if err == nil {
		var now time.Time
		now, err = b.serverTime(ctx)
		if err == nil {
			budget := 16
			rows, err = b.readReceiptWindow(ctx, now.Add(-24*time.Hour).UnixMilli(), now.UnixMilli(), &budget)
		}
	}

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	cache.rows, cache.err, cache.until = rows, err, time.Now().Add(10*time.Second)
	return rows, err
}

func (b *OKXPay) readReceiptWindow(ctx context.Context, start, end int64, budget *int) ([]okxReceipt, error) {
	if *budget <= 0 {
		return nil, fmt.Errorf("OKX history exceeds safe query limit; manual reconciliation required")
	}
	*budget--
	// before/after are exclusive timestamp bounds. Split full windows instead of
	// advancing over a timestamp shared by multiple receipts.
	params := url.Values{"ccy": {"USDT"}, "type": {"3"}, "state": {"2"}, "before": {strconv.FormatInt(start-1, 10)}, "after": {strconv.FormatInt(end+1, 10)}, "limit": {"100"}}
	var rows []okxReceipt
	if err := b.request(ctx, "/api/v5/asset/deposit-history", params, true, &rows); err != nil {
		return nil, err
	}
	if len(rows) < 100 {
		return rows, nil
	}
	if start >= end {
		return nil, fmt.Errorf("OKX history is ambiguous; manual reconciliation required")
	}
	mid := start + (end-start)/2
	left, err := b.readReceiptWindow(ctx, start, mid, budget)
	if err != nil {
		return nil, err
	}
	right, err := b.readReceiptWindow(ctx, mid+1, end, budget)
	if err != nil {
		return nil, err
	}
	return append(left, right...), nil
}
