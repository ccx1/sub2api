package service

import (
	"encoding/json"
	"errors"
	"time"
)

const vm2apiStoppedRecheckInterval = 10 * time.Minute

func vm2apiWorkResult(w *VM2APIWork, err error, now time.Time) (time.Duration, string) {
	if err == nil {
		delay := 30 * time.Second
		switch {
		case w.Binding.ObservedState == "ready":
			delay = 2 * time.Minute
		case w.Binding.ObservedState == "stopped" && w.Binding.DesiredState == "stopped":
			// 已确认停止的账号只需偶尔复核（每次复核约 9 个管理请求）；重新启用、连接或总开关变化
			// 都会把任务立即排到当前时间，不依赖这里的间隔。
			delay = vm2apiStoppedRecheckInterval
		}
		d := VM2APIDecodeSyncError(w.Binding.LastError)
		if d == nil && w.Binding.LastError != "" {
			d = &VM2APISyncError{Code: "sync_failed", Stage: "reconcile", Message: w.Binding.LastError}
		}
		if d == nil {
			return delay, ""
		}
		d.Recovered, d.PreserveReady, d.NextRetryAt = true, false, nil
		raw, _ := json.Marshal(d)
		return delay, string(raw)
	}
	delay := time.Duration(max(2, min(w.Binding.Attempts+1, 20))) * 15 * time.Second
	var remote *vm2apiHTTPError
	if errors.As(err, &remote) && remote.RetryAfter > delay {
		delay = remote.RetryAfter
	}
	d := vm2apiDescribeError(err)
	d.OccurredAt = &now
	retryAt := now.Add(delay)
	d.NextRetryAt = &retryAt
	switch d.Code {
	case "rate_limited", "timeout", "connection_failed", "upstream_unavailable", "state_changed":
		d.PreserveReady = w.Binding.ObservedState == "ready" && !w.MutationStarted && !w.ReadinessLost
	}
	raw, _ := json.Marshal(d)
	return delay, string(raw)
}

func (b VM2APIAccountBinding) syncStatus() (string, *VM2APISyncError, string) {
	d := VM2APIDecodeSyncError(b.LastError)
	message := b.LastError
	if d != nil {
		message = d.Message
		d.PreserveReady = false
	}
	if b.ObservedState == "pending" && (d == nil || d.Recovered) {
		return "pending", d, message
	}
	if d != nil {
		if d.Recovered {
			d.NextRetryAt = nil
			return "ok", d, message
		}
		if d.Retryable {
			return "retrying", d, message
		}
		return "blocked", d, message
	}
	if b.ObservedState == "error" {
		return "blocked", nil, message
	}
	if b.ObservedState == "retrying" {
		return "retrying", nil, message
	}
	if b.ObservedState == "pending" || b.ObservedState == "" {
		return "pending", nil, message
	}
	return "ok", nil, message
}

func (b VM2APIAccountBinding) MarshalJSON() ([]byte, error) {
	type bindingAlias VM2APIAccountBinding
	status, diagnostic, message := b.syncStatus()
	return json.Marshal(struct {
		bindingAlias
		LastError  string           `json:"last_error"`
		SyncStatus string           `json:"sync_status"`
		SyncError  *VM2APISyncError `json:"sync_error,omitempty"`
	}{bindingAlias(b), message, status, diagnostic})
}
