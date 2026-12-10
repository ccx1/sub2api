package provider

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"sync"
	"time"
)

type binanceReceipt struct {
	OrderID         string `json:"orderId"`
	Note            string `json:"note"`
	OrderType       string `json:"orderType"`
	TransactionID   string `json:"transactionId"`
	TransactionTime int64  `json:"transactionTime"`
	Amount          string `json:"amount"`
	Currency        string `json:"currency"`
	ReceiverInfo    struct {
		// Binance returns numeric UIDs; retain quoted-number compatibility and
		// exact digits without a float64 conversion before recipient matching.
		BinanceID json.Number `json:"binanceId"`
	} `json:"receiverInfo"`
}

// A bounded, per-credential cache combines polling from the worker and open
// checkouts. Failed requests are cached briefly as well to respect rate limits.
type binanceReceiptCache struct {
	refs  int
	gate  uidReceiptGate
	until time.Time
	rows  []binanceReceipt
	err   error
}

type binanceReceiptCacheStore struct {
	sync.Mutex
	entries map[[32]byte]*binanceReceiptCache
	now     func() time.Time
}

var binanceReceiptCaches = binanceReceiptCacheStore{entries: make(map[[32]byte]*binanceReceiptCache), now: time.Now}

func (b *BinancePay) recentReceipts(ctx context.Context) ([]binanceReceipt, error) {
	return binanceReceiptCaches.recentReceipts(ctx, b)
}

func (c *binanceReceiptCacheStore) acquire(b *BinancePay) (*binanceReceiptCache, error) {
	key := sha256.Sum256([]byte(b.apiBase + "\x00" + b.proxyURL + "\x00" + b.apiKey + "\x00" + b.secretKey))
	c.Lock()
	defer c.Unlock()
	cache := c.entries[key]
	if cache == nil {
		if len(c.entries) >= 128 {
			for key, entry := range c.entries {
				if entry.refs == 0 && !c.now().Before(entry.until) {
					delete(c.entries, key)
				}
			}
			if len(c.entries) >= 128 {
				return nil, fmt.Errorf("binance pay receipt cache is full; retry after cached requests expire")
			}
		}
		cache = &binanceReceiptCache{gate: make(uidReceiptGate, 1)}
		c.entries[key] = cache
	}
	// 等待 gate 的调用也持有引用，避免回收后为同一凭据创建第二个槽位。
	cache.refs++
	return cache, nil
}

func (c *binanceReceiptCacheStore) release(cache *binanceReceiptCache) {
	c.Lock()
	cache.refs--
	c.Unlock()
}

func (c *binanceReceiptCacheStore) recentReceipts(ctx context.Context, b *BinancePay) ([]binanceReceipt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cache, err := c.acquire(b)
	if err != nil {
		return nil, err
	}
	defer c.release(cache)
	return cache.recentReceipts(ctx, b, c.now)
}

func (cache *binanceReceiptCache) recentReceipts(ctx context.Context, b *BinancePay, now func() time.Time) ([]binanceReceipt, error) {
	if err := cache.gate.acquire(ctx); err != nil {
		return nil, err
	}
	defer cache.gate.release()
	if now().Before(cache.until) {
		return cache.rows, cache.err
	}
	var clock struct {
		ServerTime int64 `json:"serverTime"`
	}
	err := b.request(ctx, "/api/v3/time", nil, false, &clock)
	var rows []binanceReceipt
	if err == nil && clock.ServerTime <= 0 {
		err = fmt.Errorf("binance pay clock is invalid")
	}
	if err == nil {
		budget := 16
		rows, err = b.readReceiptWindow(ctx, clock.ServerTime-24*60*60*1000, clock.ServerTime, &budget)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	cache.rows, cache.err, cache.until = rows, err, now().Add(10*time.Second)
	return rows, err
}

func (b *BinancePay) readReceiptWindow(ctx context.Context, start, end int64, budget *int) ([]binanceReceipt, error) {
	if *budget <= 0 {
		return nil, fmt.Errorf("binance pay history exceeds safe query limit; manual reconciliation required")
	}
	*budget--
	var clock struct {
		ServerTime int64 `json:"serverTime"`
	}
	if err := b.request(ctx, "/api/v3/time", nil, false, &clock); err != nil {
		return nil, err
	}
	if clock.ServerTime <= 0 {
		return nil, fmt.Errorf("binance pay clock is invalid")
	}
	params := url.Values{"startTime": {strconv.FormatInt(start, 10)}, "endTime": {strconv.FormatInt(end, 10)}, "limit": {"100"}, "timestamp": {strconv.FormatInt(clock.ServerTime, 10)}, "recvWindow": {"10000"}}
	var result struct {
		Code    string           `json:"code"`
		Success bool             `json:"success"`
		Data    []binanceReceipt `json:"data"`
	}
	if err := b.request(ctx, "/sapi/v1/pay/transactions", params, true, &result); err != nil {
		return nil, err
	}
	if result.Code != "000000" || !result.Success || result.Data == nil {
		return nil, fmt.Errorf("binance pay history request was not successful")
	}
	if len(result.Data) < 100 {
		return result.Data, nil
	}
	// Never advance a timestamp cursor past records sharing the same millisecond.
	if start >= end {
		return nil, fmt.Errorf("binance pay history is ambiguous; manual reconciliation required")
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
