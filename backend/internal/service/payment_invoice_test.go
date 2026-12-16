package service

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func TestInvoiceSwitchInjection(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		enabled bool
	}{
		{"", false}, {"invalid", false}, {`{"enabled":true}`, false},
		{`{"enabled":false,"threshold":1000}`, false},
		{`{"enabled":true,"threshold":1000,"fixed_fee":1,"percent":3}`, true},
	} {
		repo := &paymentConfigSettingRepoStub{values: map[string]string{SettingKeyInvoice: tc.raw}}
		s := NewSettingService(repo, &config.Config{})
		public, err := s.GetPublicSettings(t.Context())
		require.NoError(t, err)
		require.Equal(t, tc.enabled, public.InvoiceEnabled)
		injected, err := s.GetPublicSettingsForInjection(t.Context())
		require.NoError(t, err)
		require.Equal(t, tc.enabled, injected.(*PublicSettingsInjectionPayload).InvoiceEnabled)
	}
}

func TestInvoiceFeeTiers(t *testing.T) {
	rules := InvoiceSettings{Threshold: 1000, FixedFee: 2.1, Percent: 3.125}
	for _, test := range []struct{ paid, base, fee string }{
		{"999.99", "150", "2.1"}, {"1000", "120", "3.75"}, {"1000.01", "100.01", "3.1253125"},
	} {
		got := rules.fee(decimal.RequireFromString(test.paid), decimal.RequireFromString(test.base))
		require.Equal(t, test.fee, got.String())
	}
	rules.Threshold = 1200
	require.Equal(t, "2.1", rules.fee(decimal.NewFromInt(1001), decimal.NewFromInt(120)).String())
}

func TestInvoiceSettingsValidation(t *testing.T) {
	for _, rules := range []InvoiceSettings{{}, {Threshold: 0.005}, {Threshold: 1, FixedFee: -1},
		{Threshold: 1, Percent: 100.01}, {Threshold: 1, Percent: -2}, {Threshold: 1, FixedFee: 0.000000001}} {
		require.Error(t, rules.validate())
	}
	require.NoError(t, InvoiceSettings{Threshold: 1000}.validate())
}

func TestInvoiceDecisionValidation(t *testing.T) {
	issue := InvoiceDecision{Status: "issued", InvoiceNo: "000123", DownloadURL: "https://billing.example.org/invoice.pdf"}
	require.NoError(t, issue.validate())
	for _, bad := range []string{"", "http://example.org", "https://", "https://user@example.org/file", "javascript:alert(1)", "//example.org"} {
		issue.DownloadURL = bad
		require.Error(t, issue.validate())
	}
	require.Error(t, (&InvoiceDecision{Status: "rejected", Reason: "  "}).validate())
	require.NoError(t, (&InvoiceDecision{Status: "rejected", Reason: "请核对税号"}).validate())
}
