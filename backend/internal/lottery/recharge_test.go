package lottery

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestQualificationCentsUsesPrincipalAndConfirmedRefund(t *testing.T) {
	tests := []struct {
		name  string
		order rechargeOrder
		want  int64
		valid bool
	}{
		{"historical fee rounded up", rechargeOrder{Pay: "51.52", Fee: "3"}, 5001, true},
		{"unreconstructable rounded amount", rechargeOrder{Pay: "0.01", Fee: "3"}, 0, false},
		{"credited amount bonus ignored", rechargeOrder{Pay: "100", Fee: "0", Amount: "200"}, 10000, true},
		{"refund request not finalized", rechargeOrder{Pay: "100", Fee: "0", Amount: "200", Refund: "200", Status: "REFUND_REQUESTED"}, 10000, true},
		{"refund pending not finalized", rechargeOrder{Pay: "100", Fee: "0", Amount: "200", Refund: "200", Status: "REFUND_PENDING"}, 10000, true},
		{"refund failed not deducted", rechargeOrder{Pay: "100", Fee: "0", Amount: "200", Refund: "200", Status: "REFUND_FAILED"}, 10000, true},
		{"partial confirmed proportional", rechargeOrder{Pay: "100", Fee: "0", Amount: "200", Refund: "50", Status: "PARTIALLY_REFUNDED", RefundAt: sql.NullTime{Time: testTime, Valid: true}}, 7500, true},
		{"fully refunded", rechargeOrder{Pay: "103", Fee: "3", Amount: "120", Refund: "120", Status: "REFUNDED", RefundAt: sql.NullTime{Time: testTime, Valid: true}}, 0, true},
		{"foreign no rate pending", rechargeOrder{Pay: "100", Fee: "0", Snapshot: []byte(`{"currency":"USD"}`)}, 0, false},
		{"foreign fixed snapshot", rechargeOrder{Snapshot: []byte(`{"currency":"USD","lottery_qualification":{"version":1,"currency":"USD","principal_cny":"720.00","principal":"100","cny_rate":"7.2"}}`)}, 72000, true},
		{"fixed snapshot mismatched rate", rechargeOrder{Snapshot: []byte(`{"lottery_qualification":{"version":1,"currency":"USD","principal_cny":"730","principal":"100","cny_rate":"7.2"}}`)}, 0, false},
		{"bad snapshot no fallback", rechargeOrder{Pay: "100", Fee: "0", Snapshot: []byte(`{"lottery_qualification":{}}`)}, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, valid := qualificationCents(tt.order)
			require.Equal(t, tt.valid, valid)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestHistoricalPrincipalReplaysUpwardRoundedFee(t *testing.T) {
	for _, fee := range []string{"0", "0.1", "1.5", "3", "12.3456"} {
		for _, pay := range []string{"1.00", "100.00", "103.00", "51.51", "10000.01"} {
			base, ok := historicalPrincipal(pay, fee)
			if !ok {
				continue
			}
			due := base.Add(base.Mul(mustDecimal(t, fee)).Div(mustDecimal(t, "100")).RoundCeil(2))
			require.Equal(t, pay, due.StringFixed(2))
		}
	}
}
