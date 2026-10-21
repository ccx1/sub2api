package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2PlatformOrderPreservesScope(t *testing.T) {
	cfg := ChannelMonitorV2Config{Platforms: []ChannelMonitorV2PlatformConfig{
		{Platform: "openai", Enabled: false}, {Platform: "anthropic", Enabled: true}, {Platform: "custom-provider"},
	}}
	require.NoError(t, normalizeChannelMonitorV2Config(&cfg))
	require.Equal(t, []string{"openai", "anthropic", "custom-provider"}, []string{cfg.Platforms[0].Platform, cfg.Platforms[1].Platform, cfg.Platforms[2].Platform})
	require.False(t, cfg.Platforms[0].Enabled)
	require.Len(t, cfg.Platforms, 3)
	require.Equal(t, 0, ChannelMonitorV2PlatformIndex(cfg, " OPENAI "))
	require.Equal(t, 3, ChannelMonitorV2PlatformIndex(cfg, "grok"))
}

func TestChannelMonitorV2PlatformValidation(t *testing.T) {
	for _, invalid := range []string{"", "-openai", "x/y", "x y", "平台"} {
		cfg := ChannelMonitorV2Config{Platforms: []ChannelMonitorV2PlatformConfig{{Platform: invalid}}}
		require.ErrorIs(t, normalizeChannelMonitorV2Config(&cfg), ErrChannelMonitorV2InvalidConfig)
	}
	cfg := ChannelMonitorV2Config{Platforms: []ChannelMonitorV2PlatformConfig{{Platform: "openai"}, {Platform: "OPENAI"}}}
	require.ErrorIs(t, normalizeChannelMonitorV2Config(&cfg), ErrChannelMonitorV2InvalidConfig)
	cfg.Platforms = make([]ChannelMonitorV2PlatformConfig, 65)
	require.ErrorIs(t, normalizeChannelMonitorV2Config(&cfg), ErrChannelMonitorV2InvalidConfig)
}
