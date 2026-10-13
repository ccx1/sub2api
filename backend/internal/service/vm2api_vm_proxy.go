package service

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

func (s *VM2APIService) ensureVMProxy(ctx context.Context, work *VM2APIWork, client *vm2apiClient) error {
	vm, err := client.vm(ctx, work.Binding.VMID)
	if err != nil {
		return err
	}
	if vm.VM.ProxyConfigured {
		if !vm.VM.CanImportCredential {
			return errors.New("VM 已绑定的出口当前不可用，请检查 vm2api 代理池")
		}
		return nil
	}
	connection, err := s.repo.GetConnection(ctx, work.Binding.ConnectionID)
	if err != nil || connection == nil {
		return errors.New("VM 代理分配连接不可用")
	}
	// 创建接口可在满池时返回成功；先补出口，再交接 OAuth，避免未绑定出口执行。
	err = s.mutate(ctx, work, func() error {
		if connection.ProxyID != "" {
			return client.call(ctx, http.MethodPost, "/proxies/"+url.PathEscape(connection.ProxyID)+"/bind",
				map[string]any{"vm_id": work.Binding.VMID}, nil)
		}
		return client.vmAction(ctx, work.Binding.VMID, "allocate-proxy", map[string]any{})
	})
	if vm2apiHasStatus(err, http.StatusConflict) {
		return errors.New("VM 无可用代理或代理容量已满，补充代理后自动重试")
	}
	if err != nil {
		return err
	}
	vm, err = client.vm(ctx, work.Binding.VMID)
	if err != nil {
		return err
	}
	if !vm.VM.ProxyConfigured || !vm.VM.CanImportCredential || vm.VM.OwnerUserID != connection.TenantUserID {
		return errors.New("VM 出口绑定尚未确认，暂不导入账号凭证")
	}
	return nil
}
