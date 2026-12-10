package payment

import (
	"context"
	"errors"
	"net/http/httptrace"
	"sync/atomic"
)

type refundOutcomeUnknownError struct{ cause error }

func (e *refundOutcomeUnknownError) Error() string {
	return "refund outcome unknown: " + e.cause.Error()
}
func (e *refundOutcomeUnknownError) Unwrap() error { return e.cause }

func MarkRefundOutcomeUnknown(err error) error {
	if err == nil || IsRefundOutcomeUnknown(err) {
		return err
	}
	return &refundOutcomeUnknownError{cause: err}
}

func IsRefundOutcomeUnknown(err error) bool {
	var unknown *refundOutcomeUnknownError
	return errors.As(err, &unknown)
}

// 仅包围退款写请求；配置、鉴权和订单查询必须在建立观察之前完成。
// 请求头写出后无法证明渠道没有执行，调用者只对明确拒绝绕过该分类。
func ObserveRefundRequest(ctx context.Context) (context.Context, func(error) error) {
	var sent atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteHeaders: func() { sent.Store(true) }})
	return ctx, func(err error) error {
		if err != nil && sent.Load() {
			return MarkRefundOutcomeUnknown(err)
		}
		return err
	}
}
