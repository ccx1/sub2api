package service

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

func (s *VM2APIService) deleteRemoteVM(ctx context.Context, w *VM2APIWork, connection *VM2APIConnection, client *vm2apiClient) error {
	remove := func(ctx context.Context) error {
		return client.call(ctx, http.MethodDelete, "/vms/"+url.PathEscape(w.Binding.VMID), nil, nil)
	}
	err := s.mutate(ctx, w, remove)
	if !vm2apiHasStatus(err, http.StatusConflict) {
		return err
	}
	vm, err := client.vm(ctx, w.Binding.VMID)
	if err != nil || !vm.VM.Active {
		return errors.New("VM 删除被远端拒绝，保留清理墓碑等待重试")
	}
	if err = s.activateCleanupReplacement(ctx, w, connection, client); err != nil {
		return err
	}
	return s.mutate(ctx, w, remove)
}

// 活动槽是实例全局状态，只能切换到仍受本连接、本租户控制的就绪槽。
func (s *VM2APIService) activateCleanupReplacement(ctx context.Context, w *VM2APIWork, connection *VM2APIConnection, client *vm2apiClient) error {
	bindings, err := s.repo.ListAccountBindings(ctx)
	if err != nil {
		return err
	}
	for _, candidate := range bindings {
		if candidate.AccountID == w.Binding.AccountID || candidate.ConnectionID != connection.ID || candidate.DesiredState != "ready" || candidate.ObservedState != "ready" {
			continue
		}
		eligible, err := s.cleanupReplacementReady(ctx, &candidate, connection, client)
		if err != nil {
			return err
		}
		if !eligible {
			continue
		}
		var activated struct {
			VMID string `json:"active_vm"`
		}
		err = s.mutate(ctx, w, func(ctx context.Context) error {
			ready, err := s.cleanupReplacementReady(ctx, &candidate, connection, client)
			if err != nil || !ready {
				return ErrVM2APIChanged
			}
			return client.call(ctx, http.MethodPost, "/vms/"+url.PathEscape(candidate.VMID)+"/activate", map[string]any{}, &activated)
		})
		if err != nil {
			return err
		}
		if activated.VMID != candidate.VMID {
			return errors.New("VM 活动槽切换身份尚未确认，保留清理墓碑")
		}
		source, err := client.vm(ctx, w.Binding.VMID)
		if err != nil || source.VM.Active {
			return errors.New("VM 活动槽切换尚未确认，保留清理墓碑")
		}
		return nil
	}
	return errors.New("VM 是远端活动槽，没有同租户且就绪的受托管替代槽；保留清理墓碑")
}

func (s *VM2APIService) cleanupReplacementReady(ctx context.Context, candidate *VM2APIAccountBinding, connection *VM2APIConnection, client *vm2apiClient) (bool, error) {
	if !connection.Enabled || candidate.VMID == "" || candidate.KeyID == "" || candidate.KeyCiphertext == "" {
		return false, nil
	}
	fresh, err := s.repo.GetBinding(ctx, candidate.AccountID)
	if err != nil {
		return false, err
	}
	if fresh == nil || fresh.Generation != candidate.Generation || fresh.VMID != candidate.VMID || fresh.ConnectionID != connection.ID || fresh.DesiredState != "ready" || fresh.ObservedState != "ready" {
		return false, nil
	}
	state, err := s.repo.CurrentAccount(ctx, candidate.AccountID)
	if err != nil {
		return false, err
	}
	currentConnection, err := s.repo.GetConnection(ctx, connection.ID)
	if err != nil {
		return false, err
	}
	if s.effectiveDesiredState(ctx, state, currentConnection) != "ready" || state.Account.GetExtraString("vm2api_connection_id") != connection.ID {
		return false, nil
	}
	vm, err := client.vm(ctx, candidate.VMID)
	if vm2apiHasStatus(err, http.StatusNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return vm.VM.ID == candidate.VMID && vm.VM.OwnerUserID == connection.TenantUserID && vm.VM.Platform == state.Account.Platform && vm.VM.Status == "running" && vm.VM.HasToken && vm.VM.Schedulable && vm.kernelReady(), nil
}
