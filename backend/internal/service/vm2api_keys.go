package service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
)

type vm2apiKey struct {
	ID, Name, Category, Status string
	UserID                     string   `json:"user_id"`
	GroupType                  string   `json:"group_type"`
	AllowedVMs                 []string `json:"allowed_vms"`
	VMPoolID                   string   `json:"vm_pool_id"`
	// MaxConcurrency 为空表示远端没有返回该字段（旧版本），不做对齐。
	MaxConcurrency *int `json:"max_concurrency"`
}

// vm2apiKeyConcurrency 是专属 Key 应有的并发上限：与账号并发一致（vm2api 允许 0~128，0 为不限）。
func vm2apiKeyConcurrency(a *Account) int {
	if a == nil || a.Concurrency < 1 {
		return 0
	}
	return min(a.Concurrency, 128)
}

func (k vm2apiKey) matches(w *VM2APIWork, a *Account, c *VM2APIConnection) bool {
	return k.matchesBinding(w, c) && k.GroupType == a.Platform
}

func (k vm2apiKey) matchesBinding(w *VM2APIWork, c *VM2APIConnection) bool {
	return k.Category == "oauth" && k.UserID == c.TenantUserID && (k.GroupType == PlatformAnthropic || k.GroupType == PlatformOpenAI) && k.VMPoolID == "" && len(k.AllowedVMs) == 1 && k.AllowedVMs[0] == w.Binding.VMID
}

func (c *vm2apiClient) setKeyStatus(ctx context.Context, w *VM2APIWork, connection *VM2APIConnection, status string) error {
	var reply struct {
		Item vm2apiKey `json:"item"`
	}
	if err := c.call(ctx, http.MethodPatch, "/api-keys/"+url.PathEscape(w.Binding.KeyID), map[string]any{"status": status}, &reply); err != nil {
		return err
	}
	if reply.Item.ID != w.Binding.KeyID || reply.Item.Status != status || !reply.Item.matchesBinding(w, connection) {
		return errors.New("VM 专属密钥状态或 scope 尚未确认")
	}
	return nil
}

func (c *vm2apiClient) deleteKey(ctx context.Context, id string) error {
	var reply struct {
		Deleted string `json:"deleted"`
	}
	err := c.call(ctx, http.MethodDelete, "/api-keys/"+url.PathEscape(id), nil, &reply)
	if err != nil && !vm2apiHasStatus(err, http.StatusNotFound) {
		return err
	}
	var list struct {
		Keys *[]vm2apiKey `json:"keys"`
	}
	if err = c.call(ctx, http.MethodGet, "/api-keys", nil, &list); err != nil {
		return err
	}
	if list.Keys == nil {
		return errors.New("VM 专属密钥删除状态未知")
	}
	for _, key := range *list.Keys {
		if key.ID == id {
			return errors.New("VM 专属密钥删除尚未确认")
		}
	}
	return nil
}

func (s *VM2APIService) ensureKey(ctx context.Context, w *VM2APIWork, a *Account, c *VM2APIConnection, client *vm2apiClient) error {
	if w.Binding.KeyCiphertext == "" {
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return errors.New("VM 专属密钥生成失败")
		}
		cipher, err := s.encryptor.Encrypt("sk-vm-" + hex.EncodeToString(raw))
		if err != nil {
			return errors.New("VM 专属密钥加密失败")
		}
		w.Binding.KeyCiphertext = cipher
		if err = s.repo.SaveBinding(ctx, w.Lease, w.Binding); err != nil {
			return err
		}
	}
	key, err := s.encryptor.Decrypt(w.Binding.KeyCiphertext)
	if err != nil {
		return errors.New("VM 专属密钥解密失败")
	}
	name := "Sub2API " + w.Binding.VMID
	var list struct {
		Keys []vm2apiKey `json:"keys"`
	}
	if err = client.call(ctx, http.MethodGet, "/api-keys", nil, &list); err != nil {
		return err
	}
	for _, item := range list.Keys {
		if item.ID != w.Binding.KeyID && item.Name != name {
			continue
		}
		if !item.matches(w, a, c) {
			return errors.New("远端 VM 专属密钥 scope 或属主不匹配")
		}
		var reply struct {
			Key string `json:"key"`
		}
		if err = client.call(ctx, http.MethodPost, "/api-keys/"+url.PathEscape(item.ID)+"/reveal", map[string]any{}, &reply); err != nil {
			return err
		}
		if subtle.ConstantTimeCompare([]byte(reply.Key), []byte(key)) != 1 {
			return errors.New("远端同名密钥不是当前持久化密钥，禁止覆盖")
		}
		w.Binding.KeyID = item.ID
		return s.repo.SaveBinding(ctx, w.Lease, w.Binding)
	}
	var reply struct {
		Item vm2apiKey `json:"item"`
	}
	err = s.mutate(ctx, w, func(ctx context.Context) error {
		return client.call(ctx, http.MethodPost, "/api-keys", map[string]any{"name": name, "custom_key": key, "user_id": c.TenantUserID, "category": "oauth", "group_type": a.Platform, "allowed_vms": []string{w.Binding.VMID}, "max_concurrency": vm2apiKeyConcurrency(a)}, &reply)
	})
	if err != nil {
		return err
	}
	if reply.Item.ID == "" || !reply.Item.matches(w, a, c) {
		return errors.New("vm2api 创建的 Key scope 不符合单 VM 要求")
	}
	w.Binding.KeyID = reply.Item.ID
	if err = s.repo.SaveBinding(ctx, w.Lease, w.Binding); err != nil {
		return err
	}
	// vm2api 创建接口固定为 active；在运行状态验证完成前先禁用新 Key。
	return s.mutate(ctx, w, func(ctx context.Context) error { return client.setKeyStatus(ctx, w, c, "disabled") })
}

func (s *VM2APIService) stopRemote(ctx context.Context, w *VM2APIWork, client *vm2apiClient, remove bool) error {
	var keyError error
	connection, err := s.repo.GetConnection(ctx, w.Binding.ConnectionID)
	if err != nil || connection == nil {
		return errors.New("VM 清理连接不可用")
	}
	keyFound := false
	if w.Binding.KeyID != "" || w.Binding.KeyCiphertext != "" {
		keyFound, keyError = s.recoverCleanupKey(ctx, w, client)
	}
	if keyFound && keyError == nil {
		err := s.mutate(ctx, w, func(ctx context.Context) error {
			if !remove {
				return client.setKeyStatus(ctx, w, connection, "disabled")
			}
			return client.deleteKey(ctx, w.Binding.KeyID)
		})
		if err != nil && !vm2apiHasStatus(err, http.StatusNotFound) {
			keyError = err
		}
	}
	vm, err := client.vm(ctx, w.Binding.VMID)
	if err != nil && !vm2apiHasStatus(err, http.StatusNotFound) {
		return err
	}
	if err == nil {
		if vm.VM.ID != w.Binding.VMID || (vm.VM.OwnerUserID != connection.TenantUserID && (vm.VM.OwnerUserID != "" || vm.VM.HasToken)) {
			return errors.New("远端 VM 属主不匹配，禁止清理未知资源")
		}
		err = s.mutate(ctx, w, func(ctx context.Context) error {
			return client.vmAction(ctx, w.Binding.VMID, "schedulable", map[string]any{"schedulable": false, "reason": "Sub2API disabled"})
		})
		// 调度关闭失败也必须尝试实际停止；最终从详情验证两者。
		err = s.mutate(ctx, w, func(ctx context.Context) error { return client.stopVM(ctx, w.Binding.VMID) })
		if err != nil && !vm2apiHasStatus(err, http.StatusNotFound) {
			return err
		}
		vm, err = client.vm(ctx, w.Binding.VMID)
		if err != nil && !vm2apiHasStatus(err, http.StatusNotFound) {
			return err
		}
		if err == nil && (vm.VM.Status != "stopped" || vm.VM.Schedulable || !vm.kernelStopped()) {
			return errors.New("VM 停止状态尚未确认")
		}
		// 删除可能因远端活动槽等原因长期重试；先记下 VM 已确认停止，切回本地的账号只需等到这一步。
		if remove && w.Binding.ObservedState != "stopped" {
			w.Binding.ObservedState = "stopped"
			if saveErr := s.repo.SaveBinding(ctx, w.Lease, w.Binding); saveErr != nil {
				return saveErr
			}
		}
		if err == nil && remove && keyError == nil {
			err = s.deleteRemoteVM(ctx, w, connection, client)
			if err != nil && !vm2apiHasStatus(err, http.StatusNotFound) {
				return err
			}
			_, err = client.vm(ctx, w.Binding.VMID)
			if !vm2apiHasStatus(err, http.StatusNotFound) {
				if err != nil {
					return err
				}
				return errors.New("VM 删除尚未确认")
			}
		}
	}
	if keyError != nil {
		return keyError
	}
	if remove {
		w.Binding.ObservedState = "deleted"
		w.Binding.KeyCiphertext = ""
		w.Binding.HandoffCiphertext = ""
		w.Binding.KeyID = ""
	} else {
		w.Binding.ObservedState = "stopped"
	}
	return s.repo.SaveBinding(ctx, w.Lease, w.Binding)
}

func (s *VM2APIService) recoverCleanupKey(ctx context.Context, w *VM2APIWork, client *vm2apiClient) (bool, error) {
	var list struct {
		Keys *[]vm2apiKey `json:"keys"`
	}
	if err := client.call(ctx, http.MethodGet, "/api-keys", nil, &list); err != nil {
		return false, err
	}
	if list.Keys == nil {
		return false, errors.New("VM 清理 Key 列表状态未知")
	}
	for _, k := range *list.Keys {
		if k.ID != w.Binding.KeyID && (w.Binding.KeyID != "" || k.Name != "Sub2API "+w.Binding.VMID) {
			continue
		}
		connection, err := s.repo.GetConnection(ctx, w.Binding.ConnectionID)
		if err != nil || connection == nil || connection.TenantUserID == "" || w.Binding.VMID == "" || k.ID == "" || !k.matchesBinding(w, connection) {
			return false, errors.New("远端清理 Key scope 或属主不匹配")
		}
		state, err := s.repo.CurrentAccount(ctx, w.Binding.AccountID)
		// 硬删除后墓碑仍需清理；有账号行时额外核对平台，缺行只接受仓储确认的删除状态。
		if err != nil || state == nil || (state.Account == nil && !state.Deleted) || (state.Account != nil && k.GroupType != state.Account.Platform) {
			return false, errors.New("远端清理 Key scope 或属主不匹配")
		}
		// 已持久化 ID 且实时 scope 完全一致即可清理；旧远端密文不可 reveal 不应阻塞资源回收。
		if w.Binding.KeyID != "" {
			return true, nil
		}
		plain, err := s.encryptor.Decrypt(w.Binding.KeyCiphertext)
		if err != nil || plain == "" {
			return false, errors.New("VM 专属密钥解密失败")
		}
		if err = client.verifyCleanupKeySecret(ctx, k.ID, plain); err != nil {
			return false, err
		}
		w.Binding.KeyID = k.ID
		return true, s.repo.SaveBinding(ctx, w.Lease, w.Binding)
	}
	return false, nil
}

func (c *vm2apiClient) verifyCleanupKeySecret(ctx context.Context, id, plain string) error {
	var reveal struct {
		Key string `json:"key"`
	}
	if err := c.call(ctx, http.MethodPost, "/api-keys/"+url.PathEscape(id)+"/reveal", map[string]any{}, &reveal); err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(plain), []byte(reveal.Key)) != 1 {
		return errors.New("远端同名 Key 身份不匹配")
	}
	return nil
}
