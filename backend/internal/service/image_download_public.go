package service

import (
	"context"
	"net"
)

// 代理分支也拒绝本地 DNS 返回的全部非公网地址。
func imageDownloadHostResolvesNonPublic(ctx context.Context, host string) (bool, error) {
	if isBlockedImageDownloadHost(host) {
		return true, nil
	}
	addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return false, err
	}
	if len(addresses) == 0 {
		return true, nil
	}
	for _, address := range addresses {
		if !address.IP.IsGlobalUnicast() || isPrivateIP(address.IP) {
			return true, nil
		}
	}
	return false, nil
}
