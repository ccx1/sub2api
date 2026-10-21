package repository

import "github.com/Wei-Shaw/sub2api/internal/service"

func channelMonitorV2PlatformLess(cfg service.ChannelMonitorV2Config, a, b string) bool {
	ia, ib := service.ChannelMonitorV2PlatformIndex(cfg, a), service.ChannelMonitorV2PlatformIndex(cfg, b)
	if ia != ib {
		return ia < ib
	}
	return a < b
}
