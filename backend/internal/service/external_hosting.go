package service

import (
	"context"
	"errors"
	"strings"
)

func (s *VM2APIService) ListAccountBindings(ctx context.Context) ([]VM2APIAccountBinding, error) {
	bindings, err := s.repo.ListAccountBindings(ctx)
	if err != nil {
		return nil, err
	}
	connections, err := s.repo.ListConnections(ctx)
	if err != nil {
		return nil, err
	}
	providers := make(map[string]string, len(connections))
	for _, c := range connections {
		providers[c.ID] = c.HostingProvider()
	}
	for i := range bindings {
		bindings[i].Provider = providers[bindings[i].ConnectionID]
		bindings[i].RemoteAccountID = bindings[i].ProviderState["remote_account_id"]
	}
	return bindings, nil
}

const (
	ExternalHostingProviderVM2API = "vm2api"
	ExternalHostingProviderCPS    = "cps"
)

// 老连接没有 provider 字段，按原 VM 协议处理。
func (c *VM2APIConnection) HostingProvider() string {
	if c == nil || strings.TrimSpace(c.Provider) == "" {
		return ExternalHostingProviderVM2API
	}
	return strings.ToLower(strings.TrimSpace(c.Provider))
}

func normalizeExternalHostingConnection(c *VM2APIConnection) error {
	c.Provider = c.HostingProvider()
	switch c.Provider {
	case ExternalHostingProviderVM2API:
		if c.RuntimeType == "" {
			c.RuntimeType = "docker"
		}
		if c.RuntimeType != "docker" && c.RuntimeType != "kvm" {
			return errors.New("VM 运行类型必须是 docker 或 kvm")
		}
		if strings.TrimSpace(c.TenantUserID) == "" {
			return errors.New("必须指定 vm2api 技术租户用户 ID（普通用户角色）")
		}
	case ExternalHostingProviderCPS:
		c.TenantUserID, c.ProxyID, c.RuntimeType = "", "", "docker"
	default:
		return errors.New("外部托管类型必须是 vm2api 或 cps")
	}
	return nil
}
