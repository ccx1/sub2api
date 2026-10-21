package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2ConfiguredPlatformOrder(t *testing.T) {
	cfg := service.ChannelMonitorV2Config{Platforms: []service.ChannelMonitorV2PlatformConfig{{Platform: "openai"}, {Platform: "anthropic"}}}
	require.True(t, channelMonitorV2PlatformLess(cfg, "openai", "anthropic"))
	require.False(t, channelMonitorV2PlatformLess(cfg, "anthropic", "openai"))
	require.True(t, channelMonitorV2PlatformLess(cfg, "openai", "a-custom"))
	require.True(t, channelMonitorV2PlatformLess(cfg, "a-custom", "z-custom"))
}
