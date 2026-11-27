package service

import (
	"context"
	"time"
)

const (
	paymentFulfillmentTimeout         = 2 * time.Minute
	paymentFailureFinalizationTimeout = 10 * time.Second
)

type paymentFulfillmentContextKey struct{}

// 仅在付款校验通过后或可信履约入口使用；嵌套执行不能重置已耗尽的预算。
func paymentFulfillmentContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if started, _ := ctx.Value(paymentFulfillmentContextKey{}).(bool); started {
		return ctx, func() {}
	}
	executionCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), paymentFulfillmentTimeout)
	return context.WithValue(executionCtx, paymentFulfillmentContextKey{}, true), cancel
}
