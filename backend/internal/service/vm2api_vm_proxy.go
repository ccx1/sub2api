package service

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

// ensureVMProxy 确认 VM 已绑定可用出口，返回最新的 VM 详情供后续导入判断使用。
func (s *VM2APIService) ensureVMProxy(ctx context.Context, work *VM2APIWork, client *vm2apiClient) (*vm2apiVMReply, error) {
	vm, err := client.vm(ctx, work.Binding.VMID)
	if err != nil {
		return nil, err
	}
	if vm.VM.ProxyConfigured {
		if !vm.VM.CanImportCredential {
			return nil, errors.New("VM 已绑定的出口当前不可用，请检查 vm2api 代理池")
		}
		return vm, nil
	}
	connection, err := s.repo.GetConnection(ctx, work.Binding.ConnectionID)
	if err != nil || connection == nil {
		return nil, errors.New("VM 代理分配连接不可用")
	}
	// 创建接口可在满池时返回成功；先补出口，再交接 OAuth，避免未绑定出口执行。
	err = s.mutate(ctx, work, func(ctx context.Context) error {
		if connection.ProxyID != "" {
			return client.call(ctx, http.MethodPost, "/proxies/"+url.PathEscape(connection.ProxyID)+"/bind",
				map[string]any{"vm_id": work.Binding.VMID}, nil)
		}
		return client.vmAction(ctx, work.Binding.VMID, "allocate-proxy", map[string]any{})
	})
	if vm2apiHasStatus(err, http.StatusConflict) {
		return nil, errors.New("VM 无可用代理或代理容量已满，补充代理后自动重试")
	}
	if err != nil {
		return nil, err
	}
	vm, err = client.vm(ctx, work.Binding.VMID)
	if err != nil {
		return nil, err
	}
	if !vm.VM.ProxyConfigured || !vm.VM.CanImportCredential || vm.VM.OwnerUserID != connection.TenantUserID {
		return nil, errors.New("VM 出口绑定尚未确认，暂不导入账号凭证")
	}
	return vm, nil
}
