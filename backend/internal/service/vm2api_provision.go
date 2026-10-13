package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

func (c *vm2apiClient) validateTenant(ctx context.Context, id string) error {
	var reply struct {
		Items []struct {
			ID, Role string
			Enabled  bool
		} `json:"items"`
	}
	if err := c.call(ctx, http.MethodGet, "/users", nil, &reply); err != nil {
		return err
	}
	for _, u := range reply.Items {
		if u.ID == id && u.Role == "user" && u.Enabled {
			return nil
		}
	}
	return errors.New("vm2api 技术租户必须是已启用的普通用户，不能使用管理员")
}

func vm2apiSecretCredentials(a *Account) bool {
	for _, key := range []string{"access_token", "refresh_token", "id_token", "api_key", "session_key", "sessionKey"} {
		if v, ok := a.Credentials[key].(string); ok && strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}

func (s *VM2APIService) prepareHandoff(ctx context.Context, w *VM2APIWork, a *Account) error {
	if !vm2apiSecretCredentials(a) {
		if w.Binding.ImportedDigest != "" {
			return nil
		}
		if w.Binding.HandoffCiphertext != "" {
			return nil
		}
		return errors.New("缺少 VM 导入凭证，请重新授权")
	}
	raw, err := vm2apiExport(a)
	if err != nil {
		return errors.New("VM 导入凭证编码失败")
	}
	digest := sha256.Sum256(raw)
	if w.Binding.CredentialDigest == hex.EncodeToString(digest[:]) {
		return nil
	}
	cipher, err := s.encryptor.Encrypt(string(raw))
	if err != nil {
		return errors.New("VM 导入凭证加密失败")
	}
	w.Binding.CredentialDigest = hex.EncodeToString(digest[:])
	w.Binding.HandoffCiphertext = cipher
	identity := map[string]any{"platform": a.Platform}
	for _, key := range []string{"account_uuid", "org_uuid", "chatgpt_account_id", "chatgpt_user_id", "account_id", "email", "email_address"} {
		if value := a.Credentials[key]; value != nil {
			identity[key] = value
		}
	}
	raw, _ = json.Marshal(identity)
	digest = sha256.Sum256(raw)
	w.Binding.IdentityDigest = hex.EncodeToString(digest[:])
	return s.repo.SaveBinding(ctx, w.Lease, w.Binding)
}

func (s *VM2APIService) mutate(ctx context.Context, w *VM2APIWork, fn func() error) error {
	if _, err := s.current(ctx, w); err != nil {
		return err
	}
	return fn()
}

func (s *VM2APIService) provision(ctx context.Context, w *VM2APIWork, a *Account, c *VM2APIConnection, client *vm2apiClient) error {
	vm, err := client.vm(ctx, w.Binding.VMID)
	if vm2apiHasStatus(err, http.StatusNotFound) {
		err = s.mutate(ctx, w, func() error {
			return client.call(ctx, http.MethodPost, "/vms/create", map[string]any{
				"id": w.Binding.VMID, "name": "Sub2API " + w.Binding.VMID, "platform": a.Platform,
				"runtime_type": c.RuntimeType, "proxy_id": c.ProxyID, "auto_allocate_proxy": true,
				"timezone": "America/New_York", "start": false,
			}, nil)
		})
		if err != nil && !vm2apiHasStatus(err, http.StatusConflict) {
			return err
		}
		vm, err = client.vm(ctx, w.Binding.VMID)
	}
	if err != nil {
		return err
	}
	if vm.VM.ID != w.Binding.VMID || vm.VM.Platform != a.Platform {
		return errors.New("远端 VM 身份或平台不匹配")
	}
	if vm.VM.OwnerUserID != "" && vm.VM.OwnerUserID != c.TenantUserID {
		return errors.New("远端 VM 已绑定其它属主，禁止覆盖")
	}
	if vm.VM.OwnerUserID == "" {
		if vm.VM.HasToken {
			return errors.New("未隔离 VM 已存在凭证，禁止覆盖")
		}
		err = s.mutate(ctx, w, func() error {
			return client.call(ctx, http.MethodPatch, "/vms/"+url.PathEscape(w.Binding.VMID)+"/owner", map[string]any{"user_id": c.TenantUserID}, nil)
		})
		if err != nil {
			return err
		}
		vm, err = client.vm(ctx, w.Binding.VMID)
		if err != nil {
			return err
		}
		if vm.VM.OwnerUserID != c.TenantUserID {
			return errors.New("VM 技术租户隔离验证失败")
		}
	}
	if err = s.ensureVMProxy(ctx, w, client); err != nil {
		return err
	}
	if w.Binding.CredentialDigest != w.Binding.ImportedDigest {
		plain, e := s.encryptor.Decrypt(w.Binding.HandoffCiphertext)
		if e != nil {
			return errors.New("VM 导入凭证解密失败")
		}
		var account json.RawMessage = []byte(plain)
		err = s.mutate(ctx, w, func() error {
			return client.call(ctx, http.MethodPost, "/vms/import", map[string]any{"vm_id": w.Binding.VMID, "sub2api": account}, nil)
		})
		if err != nil {
			return err
		}
		w.Binding.ImportedDigest = w.Binding.CredentialDigest
		if err = s.repo.SaveBinding(ctx, w.Lease, w.Binding); err != nil {
			return err
		}
	}
	if err = s.ensureKey(ctx, w, a, c, client); err != nil {
		return err
	}
	vm, err = client.vm(ctx, w.Binding.VMID)
	if err != nil {
		return err
	}
	if !vm.VM.HasToken {
		return errors.New("VM 凭证尚未就绪")
	}
	if vm.VM.Status != "running" {
		err = s.mutate(ctx, w, func() error { return client.vmAction(ctx, w.Binding.VMID, "start", map[string]any{}) })
		if err != nil {
			return err
		}
	}
	err = s.mutate(ctx, w, func() error {
		return client.vmAction(ctx, w.Binding.VMID, "schedulable", map[string]any{"schedulable": true})
	})
	if err != nil {
		return err
	}
	vm, err = client.vm(ctx, w.Binding.VMID)
	if err != nil {
		return err
	}
	if vm.VM.Status != "running" || !vm.VM.HasToken || !vm.VM.Schedulable || vm.VM.OwnerUserID != c.TenantUserID || !vm.kernelReady() {
		return errors.New("VM 运行与调度状态验证失败")
	}
	err = s.mutate(ctx, w, func() error {
		return client.setKeyStatus(ctx, w, c, "active")
	})
	if err != nil {
		return err
	}
	if _, err = s.current(ctx, w); err != nil {
		return err
	}
	w.Binding.ObservedState = "ready"
	w.Binding.HandoffCiphertext = ""
	return s.repo.CompleteReady(ctx, w.Lease, w.Binding)
}
