package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type VM2APISyncError struct {
	Code          string     `json:"code"`
	Stage         string     `json:"stage"`
	Message       string     `json:"message"`
	HTTPStatus    int        `json:"http_status,omitempty"`
	OccurredAt    *time.Time `json:"occurred_at,omitempty"`
	NextRetryAt   *time.Time `json:"next_retry_at,omitempty"`
	Retryable     bool       `json:"retryable"`
	PreserveReady bool       `json:"preserve_ready,omitempty"`
	Recovered     bool       `json:"recovered,omitempty"`
}

type vm2apiFailureError struct {
	stage, code, message string
	retryable            bool
}

func (e *vm2apiFailureError) Error() string { return e.message }

func vm2apiFailure(stage, code, message string, retryable bool) error {
	return &vm2apiFailureError{stage: stage, code: code, message: message, retryable: retryable}
}

type vm2apiTransportError struct {
	Stage string
	Cause error
	// Unsent 表示请求确定没有到达 vm2api（本地排队被取消、连不上），远端不会有任何副作用。
	Unsent bool
}

func (e *vm2apiTransportError) Error() string { return "vm2api 管理接口连接失败" }
func (e *vm2apiTransportError) Unwrap() error { return e.Cause }

// 本地限流结论：请求没有发到 vm2api，不带远端 HTTP 状态展示。
const (
	vm2apiLocalCooldownCode = "local_cooldown"
	vm2apiLocalPacingCode   = "local_pacing"
)

func vm2apiDescribeError(err error) *VM2APISyncError {
	d := &VM2APISyncError{Code: "sync_failed", Stage: "reconcile", Message: "VM 同步失败，请检查连接和账号配置"}
	var remote *vm2apiHTTPError
	var transport *vm2apiTransportError
	var failure *vm2apiFailureError
	switch {
	case errors.As(err, &remote):
		d.HTTPStatus, d.Stage, d.Message = remote.Status, remote.Stage, remote.Error()
		d.Code, d.Retryable = vm2apiHTTPFailureCategory(remote.Status)
		if remote.Code == vm2apiLocalCooldownCode || remote.Code == vm2apiLocalPacingCode {
			d.HTTPStatus = 0
		}
	case errors.As(err, &failure):
		d.Code, d.Stage, d.Message, d.Retryable = failure.code, failure.stage, failure.message, failure.retryable
	case errors.Is(err, ErrVM2APIChanged):
		d.Code, d.Message, d.Retryable = "state_changed", ErrVM2APIChanged.Error(), true
	case errors.As(err, &transport):
		d.Code, d.Stage, d.Message, d.Retryable = "connection_failed", transport.Stage, transport.Error(), true
		var timeout net.Error
		if errors.As(transport.Cause, &timeout) && timeout.Timeout() {
			d.Code, d.Message = "timeout", "vm2api 管理接口请求超时"
		}
	case errors.Is(err, context.DeadlineExceeded):
		d.Code, d.Message, d.Retryable = "timeout", "VM 同步超时，等待重试", true
	case errors.Is(err, context.Canceled):
		d.Code, d.Message, d.Retryable = "state_changed", "VM 同步已取消，等待重试", true
	default:
		if local := vm2apiKnownFailure(err); local != nil {
			d.Code, d.Stage, d.Message, d.Retryable = local.code, local.stage, local.message, local.retryable
		}
	}
	if d.Stage == "" {
		d.Stage = "reconcile"
	}
	return d
}

func vm2apiHTTPFailureCategory(status int) (string, bool) {
	switch {
	case status == http.StatusTooManyRequests:
		return "rate_limited", true
	case status == http.StatusRequestTimeout:
		return "timeout", true
	case status >= 500:
		return "upstream_unavailable", true
	case status == http.StatusUnauthorized:
		return "unauthorized", false
	case status == http.StatusForbidden:
		return "forbidden", false
	default:
		return "invalid_response", false
	}
}

func VM2APIDecodeSyncError(message string) *VM2APISyncError {
	var d VM2APISyncError
	if json.Unmarshal([]byte(message), &d) != nil || d.Code == "" || d.Message == "" {
		return nil
	}
	return &d
}

func VM2APIFailureState(message string) string {
	d := VM2APIDecodeSyncError(message)
	if d != nil && d.PreserveReady {
		return "ready"
	}
	if d != nil && d.Retryable {
		return "retrying"
	}
	return "error"
}

func vm2apiResponseErrorCode(body io.Reader) string {
	var reply struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.NewDecoder(io.LimitReader(body, 8<<10)).Decode(&reply) != nil {
		return ""
	}
	switch reply.Error.Code {
	case "gateway_rate_limit", "invalid_api_key", "missing_api_key",
		// 建 VM 的 409/404 原因：出口失效或绑满、指定出口不存在、本机 KVM 不可用、参数不被接受。
		"proxy_unavailable", "proxy_not_found", "kvm_unavailable",
		"invalid_runtime_type", "invalid_machine", "invalid_create_schedule":
		return reply.Error.Code
	default:
		return ""
	}
}

func vm2apiRetryAfter(value string, now time.Time) time.Duration {
	if seconds, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64); err == nil && seconds > 0 {
		return time.Duration(min(seconds, 24*60*60)) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil && at.After(now) {
		return min(at.Sub(now), 24*time.Hour)
	}
	return 0
}
