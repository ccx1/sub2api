package dto

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestLotteryHistoryPublicNotesKeepOrdinaryCodeNotesPrivate(t *testing.T) {
	for _, kind := range []string{service.RedeemTypeLotteryReward, service.RedeemTypeLotteryExchange, service.RedeemTypeLotteryPurchase} {
		record := RedeemCodeFromService(&service.RedeemCode{Type: kind, Notes: "幸运抽奖获得：幸运红包"})
		require.NotNil(t, record.Notes)
		require.Equal(t, "幸运抽奖获得：幸运红包", *record.Notes)
	}
	record := RedeemCodeFromService(&service.RedeemCode{Type: service.RedeemTypeBalance, Notes: "仅管理员可见"})
	require.Nil(t, record.Notes)
}
