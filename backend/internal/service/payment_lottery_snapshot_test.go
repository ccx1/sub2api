package service

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestLotteryPaymentSnapshotFreezesActualPrincipal(t *testing.T) {
	selection := &payment.InstanceSelection{ProviderKey: payment.TypeAlipay}
	request := CreateOrderRequest{OrderType: payment.OrderTypeBalance}
	snapshot := addLotteryQualificationSnapshot(map[string]any{"merchant_id": "test-merchant"}, selection, request, 49.95)
	value := snapshot["lottery_qualification"].(map[string]any)
	require.Equal(t, "49.95", value["principal"])
	require.Equal(t, "49.95", value["principal_cny"])
	require.Equal(t, "1", value["cny_rate"])
	require.Equal(t, "test-merchant", snapshot["merchant_id"])
}

func TestLotteryPaymentSnapshotDoesNotGuessForeignExchange(t *testing.T) {
	selection := &payment.InstanceSelection{ProviderKey: payment.TypeStripe, Config: map[string]string{"currency": "USD"}}
	snapshot := addLotteryQualificationSnapshot(nil, selection, CreateOrderRequest{OrderType: payment.OrderTypeBalance}, 25)
	value := snapshot["lottery_qualification"].(map[string]any)
	require.Equal(t, "USD", value["currency"])
	require.Equal(t, "25", value["principal"])
	require.NotContains(t, value, "cny_rate")
	require.NotContains(t, value, "principal_cny")
}

func TestLotteryPaymentSnapshotExcludesSubscriptionAndFreeValue(t *testing.T) {
	require.Nil(t, addLotteryQualificationSnapshot(nil, nil, CreateOrderRequest{OrderType: payment.OrderTypeSubscription}, 100))
	require.Nil(t, addLotteryQualificationSnapshot(nil, nil, CreateOrderRequest{OrderType: payment.OrderTypeBalance}, 0))
}
