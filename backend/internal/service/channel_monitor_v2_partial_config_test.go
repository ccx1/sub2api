package service

import (
	"context"
	"github.com/stretchr/testify/require"
	"testing"
)

type partialMonitorConfigRepo struct {
	channelMonitorV2RepoStub
	saved ChannelMonitorV2Config
}

func (r *partialMonitorConfigRepo) UpdateConfig(_ context.Context, c ChannelMonitorV2Config, _ int) (*ChannelMonitorV2Config, error) {
	r.saved = c
	return &c, nil
}

func TestChannelMonitorV2PartialSavePreservesPlatformOrderAndDisabledState(t *testing.T) {
	r := &partialMonitorConfigRepo{}
	r.config = ChannelMonitorV2Config{}
	r.config.Platforms = []ChannelMonitorV2PlatformConfig{{Platform: "custom", Enabled: true, Models: []string{"model"}}, {Platform: "openai", Enabled: false}}
	require.NoError(t, normalizeChannelMonitorV2Config(&r.config))
	s := NewChannelMonitorV2Service(r)
	c := r.config
	c.Platforms = nil
	_, err := s.UpdateConfig(context.Background(), c, c.Version, 7)
	require.NoError(t, err)
	require.Equal(t, r.config.Platforms, r.saved.Platforms)
}
