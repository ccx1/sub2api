package service

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

func validChannelMonitorV2Platform(platform string) bool {
	if platform == "" || len(platform) > 64 {
		return false
	}
	for i, r := range platform {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || i > 0 && (r == '_' || r == '-') {
			continue
		}
		return false
	}
	return true
}

// ChannelMonitorV2PlatformIndex 保留管理员提交的展示顺序，不补开已关闭的平台。
func ChannelMonitorV2PlatformIndex(cfg ChannelMonitorV2Config, platform string) int {
	platform = strings.ToLower(strings.TrimSpace(platform))
	for i, item := range cfg.Platforms {
		if item.Platform == platform {
			return i
		}
	}
	return len(cfg.Platforms)
}

func ChannelMonitorV2PlatformLabel(platform string) string {
	if spec, ok := domain.LookupPlatform(platform); ok && spec.DisplayName != "" {
		return spec.DisplayName
	}
	if platform == "kiro" {
		return "Kiro"
	}
	if platform == PlatformComposite {
		return "Composite"
	}
	return platform
}
