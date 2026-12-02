package service

import (
	"context"
	"errors"
	"strings"
)

// 管理操作允许暂停中的账号查询/恢复额度，但不能访问旧连接或其它租户的 VM。
// fresh=false 供只读查询复用近期的属主确认；会改变远端状态或消耗次数的操作必须传 true。
func (s *VM2APIService) accountManagementClient(ctx context.Context, account *Account, fresh bool) (*vm2apiClient, string, error) {
	binding, connection, current, err := s.accountManagementBinding(ctx, account)
	if err != nil {
		return nil, "", err
	}
	if connection.HostingProvider() != ExternalHostingProviderVM2API {
		return nil, "", cpsHostingQuotaUnsupported()
	}
	return s.managementBindingClient(ctx, binding, current.Platform, fresh)
}

func (s *VM2APIService) accountManagementBinding(ctx context.Context, account *Account) (*VM2APIAccountBinding, *VM2APIConnection, *Account, error) {
	if s == nil || s.repo == nil || !s.encryptionConfigured || account == nil || !account.IsVM2APIExecution() {
		return nil, nil, nil, ErrVM2APINotReady
	}
	enabled, err := s.FeatureEnabled(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	if !enabled {
		return nil, nil, nil, ErrVM2APINotReady
	}
	state, err := s.repo.CurrentAccount(ctx, account.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	if state == nil || state.Deleted || state.Account == nil || !state.Account.IsVM2APIExecution() ||
		state.Account.Platform != account.Platform || state.Account.Type != account.Type {
		return nil, nil, nil, ErrVM2APIChanged
	}
	binding, err := s.repo.GetBinding(ctx, account.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	connectionID := state.Account.GetExtraString(VM2APIConnectionIDExtraKey)
	if binding == nil || binding.ConnectionID != connectionID ||
		connectionID != account.GetExtraString(VM2APIConnectionIDExtraKey) || binding.DesiredState == "deleted" ||
		(binding.ObservedState != "ready" && binding.ObservedState != "stopped") {
		return nil, nil, nil, ErrVM2APINotReady
	}
	connection, err := s.repo.GetConnection(ctx, connectionID)
	if err != nil {
		return nil, nil, nil, err
	}
	if connection == nil || !connection.Enabled || connection.ID != connectionID ||
		connection.HostingProvider() == ExternalHostingProviderVM2API && strings.TrimSpace(binding.VMID) == "" {
		return nil, nil, nil, ErrVM2APINotReady
	}
	return binding, connection, state.Account, nil
}

func (s *VM2APIService) managementBindingClient(ctx context.Context, binding *VM2APIAccountBinding, platform string, fresh bool) (*vm2apiClient, string, error) {
	connection, err := s.repo.GetConnection(ctx, binding.ConnectionID)
	if err != nil {
		return nil, "", err
	}
	if connection == nil || !connection.Enabled {
		return nil, "", ErrVM2APINotReady
	}
	// 界面触发的查询只短暂排队，不挤占后台同步的管理接口额度。
	client, err := s.interactiveManagementClient(connection)
	if err != nil {
		return nil, "", err
	}
	if !fresh && client.ownerVerified(binding.VMID, connection.TenantUserID, platform) {
		return client, binding.VMID, nil
	}
	vm, err := client.vm(ctx, binding.VMID)
	if err != nil {
		return nil, "", err
	}
	if vm.VM.ID != binding.VMID || vm.VM.Platform != platform || vm.VM.OwnerUserID != connection.TenantUserID {
		return nil, "", errors.New("VM 托管账号绑定身份不一致")
	}
	client.rememberOwner(binding.VMID, connection.TenantUserID, platform)
	return client, binding.VMID, nil
}
