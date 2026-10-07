package repository

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func astraSourcePolicyIdentity(account *service.Account, selection service.ProxyPoolSelection) string {
	selection.IDs = append([]int64(nil), selection.IDs...)
	slices.Sort(selection.IDs)
	value := struct {
		Selection          service.ProxyPoolSelection
		Scope, EmptyPolicy string
		GroupID            int64
	}{selection, account.RandomProxyPoolScope(), account.RandomProxyEmptyPoolPolicy(), account.RandomProxyGroupID()}
	raw, _ := json.Marshal(value)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func (s *astraSourceProxySnapshot) lease(proxy *service.Proxy) *service.AstraSourceProxyLease {
	now := time.Now()
	expires := now.Add(4 * time.Minute)
	if duration := s.selection.MaxReuseDuration; duration > 0 && now.Add(duration).Before(expires) {
		expires = now.Add(duration)
	}
	if s.source.ExpiresAt != nil && s.source.ExpiresAt.Before(expires) {
		expires = *s.source.ExpiresAt
	}
	lease := &service.AstraSourceProxyLease{ID: "direct", Name: "直连", ExitIdentity: "direct", SourceAccountID: s.source.ID, PolicyIdentity: s.policyIdentity, ExpiresAt: expires}
	identity := "direct"
	if proxy != nil {
		copy := *proxy
		lease.Proxy = &copy
		lease.ID = "proxy:" + strconv.FormatInt(proxy.ID, 10)
		lease.Name = proxy.Name
		if lease.Name == "" {
			lease.Name = "代理 #" + strconv.FormatInt(proxy.ID, 10)
		}
		lease.Country, _ = proxyEgressCountry(proxy, s.health[proxy.ID])
		identity = service.ProxyProbeIdentity(proxy)
		lease.ExitIdentity = s.ips[proxy.ID]
		if lease.ExitIdentity == "" {
			lease.ExitIdentity = "proxy:" + identity
		}
		if proxy.ExpiresAt != nil && proxy.ExpiresAt.Before(lease.ExpiresAt) {
			lease.ExpiresAt = *proxy.ExpiresAt
		}
	}
	lease.Identity = fmt.Sprintf("%x", sha256.Sum256([]byte(identity+"\x00"+lease.ExitIdentity)))
	return lease
}
