//go:build unit

package service

import (
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestBEpusdtLegacyExternalModeEquivalent(t *testing.T) {
	old := map[string]string{"apiBase": "https://gateway.example", "currency": "USD", "apiToken": "secret"}
	next := map[string]string{"mode": "external", "apiBase": "https://gateway.example", "currency": "USD", "apiToken": "secret"}
	require.False(t, hasPendingOrderProtectedConfigChange(payment.TypeBEpusdt, old, next))
	next["mode"] = "embedded"
	require.True(t, hasPendingOrderProtectedConfigChange(payment.TypeBEpusdt, old, next))
}
