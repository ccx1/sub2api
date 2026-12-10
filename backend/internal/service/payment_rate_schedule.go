package service

import (
	"context"
	"sort"
	"time"
)

const paymentRateRefreshInterval = 15 * time.Minute

// 每轮限制外部请求数量，手动价和未配置的币对永远不访问外部源。
func (s *PaymentConfigService) syncDuePaymentRates(ctx context.Context) error {
	if s == nil {
		return nil
	}
	var due []uidRateRecord
	for _, crypto := range append([]string{""}, chainRateCryptos...) {
		for _, currency := range uidRateCurrencies {
			record, exists, err := s.readRate(ctx, crypto, currency)
			if err != nil {
				return err
			}
			if exists && record.Policy.Source != "manual" && time.Since(record.AttemptedAt) >= paymentRateRefreshInterval {
				due = append(due, record)
			}
		}
	}
	sort.SliceStable(due, func(i, j int) bool { return due[i].AttemptedAt.Before(due[j].AttemptedAt) })
	var firstErr error
	for i, record := range due {
		if i >= 2 {
			break
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.syncRate(ctx, record.Policy.Crypto, record.Policy.Currency); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
