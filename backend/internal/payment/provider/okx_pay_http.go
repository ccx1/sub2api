package provider

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Every production request is a GET to the fixed OKX host. Upstream text and
// transport errors may contain credentials, so only local errors are returned.
func (b *OKXPay) request(ctx context.Context, path string, params url.Values, signed bool, target any) error {
	if q := params.Encode(); q != "" {
		path += "?" + q
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.apiBase+path, nil)
	if err != nil {
		return fmt.Errorf("OKX request could not be created")
	}
	if signed {
		now, err := b.serverTime(ctx)
		if err != nil {
			return err
		}
		timestamp := now.UTC().Format("2006-01-02T15:04:05.000Z")
		mac := hmac.New(sha256.New, []byte(b.secretKey))
		_, _ = mac.Write([]byte(timestamp + http.MethodGet + path))
		req.Header.Set("OK-ACCESS-KEY", b.apiKey)
		req.Header.Set("OK-ACCESS-PASSPHRASE", b.passphrase)
		req.Header.Set("OK-ACCESS-TIMESTAMP", timestamp)
		req.Header.Set("OK-ACCESS-SIGN", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	}
	resp, err := b.httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("OKX connection failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("OKX HTTP status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || len(raw) > 2<<20 {
		return fmt.Errorf("invalid OKX response")
	}
	var envelope struct {
		Code string          `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &envelope) != nil || envelope.Code != "0" || len(envelope.Data) == 0 || string(envelope.Data) == "null" {
		return fmt.Errorf("OKX request was not successful")
	}
	if json.Unmarshal(envelope.Data, target) != nil {
		return fmt.Errorf("invalid OKX response data")
	}
	return nil
}

func (b *OKXPay) serverTime(ctx context.Context) (time.Time, error) {
	var rows []struct {
		TS string `json:"ts"`
	}
	if err := b.request(ctx, "/api/v5/public/time", nil, false, &rows); err != nil {
		return time.Time{}, err
	}
	if len(rows) != 1 {
		return time.Time{}, fmt.Errorf("invalid OKX clock")
	}
	ms, err := strconv.ParseInt(rows[0].TS, 10, 64)
	if err != nil || ms <= 0 {
		return time.Time{}, fmt.Errorf("invalid OKX clock")
	}
	return time.UnixMilli(ms), nil
}

func (b *OKXPay) validateAccount(ctx context.Context) error {
	var accounts []struct {
		UID        string `json:"uid"`
		MainUID    string `json:"mainUid"`
		Permission string `json:"perm"`
	}
	if err := b.request(ctx, "/api/v5/account/config", nil, true, &accounts); err != nil {
		return err
	}
	if len(accounts) != 1 || accounts[0].UID != b.receiverID || accounts[0].MainUID != b.receiverID {
		return fmt.Errorf("OKX recipient UID must match the API main account")
	}
	if strings.TrimSpace(accounts[0].Permission) != "read_only" {
		return fmt.Errorf("OKX requires a read-only API key")
	}
	return nil
}
