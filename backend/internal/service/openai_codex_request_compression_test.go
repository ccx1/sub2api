package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCodexAccountRequestCompression(t *testing.T) {
	for _, tc := range []struct {
		platform, kind string
		value          any
		want           bool
	}{
		{PlatformOpenAI, AccountTypeOAuth, true, true},
		{PlatformOpenAI, AccountTypeSetupToken, true, true},
		{PlatformOpenAI, AccountTypeOAuth, false, false},
		{PlatformOpenAI, AccountTypeOAuth, nil, false},
		{PlatformOpenAI, AccountTypeOAuth, "true", false},
		{PlatformOpenAI, AccountTypeAPIKey, true, false},
		{PlatformAnthropic, AccountTypeOAuth, true, false},
	} {
		account := &Account{Platform: tc.platform, Type: tc.kind, Extra: map[string]any{"codex_request_compression": tc.value}}
		enabled, configured := CodexAccountRequestCompression(WithCodexAccountRequestCompression(context.Background(), account))
		require.True(t, configured)
		require.Equal(t, tc.want, enabled)
	}
	enabled, configured := CodexAccountRequestCompression(context.Background())
	require.False(t, enabled)
	require.False(t, configured)
}
