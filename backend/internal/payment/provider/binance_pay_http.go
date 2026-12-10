package provider

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func (b *BinancePay) request(ctx context.Context, path string, params url.Values, signed bool, target any) error {
	if params == nil {
		params = url.Values{}
	}
	query := params.Encode()
	if signed {
		mac := hmac.New(sha256.New, []byte(b.secretKey))
		_, _ = mac.Write([]byte(query))
		query += "&signature=" + hex.EncodeToString(mac.Sum(nil))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.apiBase+path+"?"+query, nil)
	if err != nil {
		return fmt.Errorf("binance pay request could not be created")
	}
	if signed {
		req.Header.Set("X-MBX-APIKEY", b.apiKey)
	}
	resp, err := b.httpClient.Do(req)
	// net/http errors include the signed URL; never propagate them to logs.
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("binance pay connection failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("binance pay HTTP status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20+1))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || len(raw) > 2<<20 {
		return fmt.Errorf("binance pay response is invalid")
	}
	if err = json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("binance pay response is invalid")
	}
	return nil
}

// Check identity before displaying payment instructions, not after money is sent.
func (b *BinancePay) validateAccount(ctx context.Context) error {
	var clock struct {
		ServerTime int64 `json:"serverTime"`
	}
	if err := b.request(ctx, "/api/v3/time", nil, false, &clock); err != nil {
		return err
	}
	if clock.ServerTime <= 0 {
		return fmt.Errorf("binance pay clock is invalid")
	}
	params := url.Values{"timestamp": {strconv.FormatInt(clock.ServerTime, 10)}, "recvWindow": {"10000"}}
	var permissions map[string]json.RawMessage
	if err := b.request(ctx, "/sapi/v1/account/apiRestrictions", params, true, &permissions); err != nil {
		return err
	}
	reading := false
	for k, v := range permissions {
		if !strings.HasPrefix(k, "enable") && k != "permitsUniversalTransfer" {
			continue
		}
		enabled := false
		if string(v) == "null" || json.Unmarshal(v, &enabled) != nil {
			return fmt.Errorf("binance pay permission response is invalid")
		}
		if k == "enableReading" {
			reading = enabled
			continue
		}
		if enabled && (strings.HasPrefix(k, "enable") && k != "enableFixReadOnly" || k == "permitsUniversalTransfer") {
			return fmt.Errorf("binance pay requires a read-only API key")
		}
	}
	if !reading {
		return fmt.Errorf("binance pay reading permission is required")
	}
	if err := b.request(ctx, "/api/v3/time", nil, false, &clock); err != nil {
		return err
	}
	if clock.ServerTime <= 0 {
		return fmt.Errorf("binance pay clock is invalid")
	}
	params.Set("timestamp", strconv.FormatInt(clock.ServerTime, 10))
	params.Set("omitZeroBalances", "true")
	var account struct {
		UID json.Number `json:"uid"`
	}
	if err := b.request(ctx, "/api/v3/account", params, true, &account); err != nil {
		return err
	}
	if account.UID.String() != b.receiverID {
		return fmt.Errorf("binance pay recipient UID does not match the API account")
	}
	return nil
}
