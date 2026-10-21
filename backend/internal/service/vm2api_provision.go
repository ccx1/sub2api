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
	return vm2apiFailure("validate_tenant", "tenant_invalid", "vm2api 技术租户必须是已启用的普通用户，不能使用管理员", false)
}

func vm2apiSecretCredentials(a *Account) bool {
	for _, key := range vm2apiSecretCredentialKeys {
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
		return vm2apiFailure("import_credentials", "credentials_missing", "缺少 VM 导入凭证，请重新授权", false)
	}
	raw, err := vm2apiExport(a)
	if err != nil {
		return vm2apiFailure("import_credentials", "credentials_invalid", "VM 导入凭证编码失败", false)
	}
	// 摘要只覆盖令牌：交接完成前改名、改备注不应把同一份（可能已被 VM 刷新作废的）令牌再推一次。
	digest := vm2apiCredentialDigest(a)
	if w.Binding.CredentialDigest == digest {
		return nil
	}
	if legacy := vm2apiLegacyCredentialDigest(raw); w.Binding.CredentialDigest != "" && w.Binding.CredentialDigest == legacy {
		// 升级前按整份导出计算的摘要：内容没变，只换算法，保留已导入状态。
		if w.Binding.ImportedDigest == legacy {
			w.Binding.ImportedDigest = digest
		}
		w.Binding.CredentialDigest = digest
		return s.repo.SaveBinding(ctx, w.Lease, w.Binding)
	}
	cipher, err := s.encryptor.Encrypt(string(raw))
	if err != nil {
		return vm2apiFailure("import_credentials", "credentials_invalid", "VM 导入凭证加密失败", false)
	}
	w.Binding.CredentialDigest = digest
	w.Binding.HandoffCiphertext = cipher
	identity := map[string]any{"platform": a.Platform}
	for _, key := range []string{"account_uuid", "org_uuid", "chatgpt_account_id", "chatgpt_user_id", "account_id", "email", "email_address"} {
		if value := a.Credentials[key]; value != nil {
			identity[key] = value
		}
	}
	raw, _ = json.Marshal(identity)
	sum := sha256.Sum256(raw)
	w.Binding.IdentityDigest = hex.EncodeToString(sum[:])
	return s.repo.SaveBinding(ctx, w.Lease, w.Binding)
}

func (s *VM2APIService) mutate(ctx context.Context, w *VM2APIWork, fn func(context.Context) error) error {
	s.featureMu.RLock()
	defer s.featureMu.RUnlock()
	mutate := func(guarded context.Context) error {
		if _, err := s.current(guarded, w); err != nil {
			return err
		}
		w.MutationStarted = true
		return fn(guarded)
	}
	if repo, ok := s.repo.(VM2APIFeatureMutationRepository); ok {
		return repo.WithVM2APIFeatureMutation(ctx, w.Binding.DesiredState == "ready", mutate)
	}
	return mutate(ctx)
}

// vm2apiVMConcurrency 是 VM 槽位应有的并发：与账号并发一致，sub2api 不会向一个账号发出更多请求。
// 0 表示账号没有配置并发，沿用 vm2api 的默认值。
func vm2apiVMConcurrency(a *Account) int {
	if a == nil || a.Concurrency < 1 {
		return 0
	}
	return min(a.Concurrency, 256)
}

// vm2api 建 VM 的 409 不只表示 ID 已存在：指定出口已满或失效、本机 KVM 不可用也是 409。
// 只有不带错误码的 409（vm id exists）才能当作“已经建好”，其余按具体原因报告。
func vm2apiCreateConflictExists(err error) bool {
	var remote *vm2apiHTTPError
	return errors.As(err, &remote) && remote.Status == http.StatusConflict && remote.Code == ""
}

func vm2apiCreateFailure(err error) error {
	var remote *vm2apiHTTPError
	if !errors.As(err, &remote) {
		return err
	}
	switch remote.Code {
	case "proxy_unavailable", "proxy_not_found":
		return vm2apiFailure("create_vm", "proxy_unavailable",
			"连接指定的远端出口不可用或已绑满（vm2api 每个出口默认最多绑 5 台 VM）；请在 vm2api 调整出口，或清空连接的远端代理 ID 改为自动分配", true)
	case "kvm_unavailable":
		return vm2apiFailure("create_vm", "connection_invalid", "vm2api 本机 KVM 不可用；请修复 KVM，或新增运行方式为 docker 的连接", false)
	case "invalid_runtime_type", "invalid_machine", "invalid_create_schedule":
		return vm2apiFailure("create_vm", "connection_invalid", "vm2api 拒绝了建 VM 参数，请检查连接的运行方式与 vm2api 版本", false)
	}
	return err
}

func (s *VM2APIService) provision(ctx context.Context, w *VM2APIWork, a *Account, c *VM2APIConnection, client *vm2apiClient) error {
	if w.Binding.CredentialDigest != w.Binding.ImportedDigest {
		if err := s.rejectDuplicateIdentity(ctx, w, a); err != nil {
			return err
		}
	}
	vm, err := client.vm(ctx, w.Binding.VMID)
	if vm2apiHasStatus(err, http.StatusNotFound) {
		create := map[string]any{
			"id": w.Binding.VMID, "name": "Sub2API " + w.Binding.VMID, "platform": a.Platform,
			"runtime_type": c.RuntimeType, "proxy_id": c.ProxyID, "auto_allocate_proxy": true,
			"timezone": "America/New_York", "start": false,
		}
		if n := vm2apiVMConcurrency(a); n > 0 {
			create["max_concurrency"] = n
		}
		err = s.mutate(ctx, w, func(ctx context.Context) error {
			return client.call(ctx, http.MethodPost, "/vms/create", create, nil)
		})
		if err != nil && !vm2apiCreateConflictExists(err) {
			return vm2apiCreateFailure(err)
		}
		vm, err = client.vm(ctx, w.Binding.VMID)
	}
	if err != nil {
		return err
	}
	if vm.VM.ID != w.Binding.VMID || vm.VM.Platform != a.Platform {
		return vm2apiFailure("verify_owner", "binding_mismatch", "远端 VM 身份或平台不匹配", false)
	}
	if vm.VM.OwnerUserID != "" && vm.VM.OwnerUserID != c.TenantUserID {
		return vm2apiFailure("verify_owner", "binding_mismatch", "远端 VM 已绑定其它属主，禁止覆盖", false)
	}
	if vm.VM.OwnerUserID == "" {
		if vm.VM.HasToken {
			return vm2apiFailure("verify_owner", "binding_mismatch", "未隔离 VM 已存在凭证，禁止覆盖", false)
		}
		err = s.mutate(ctx, w, func(ctx context.Context) error {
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
			return vm2apiFailure("verify_owner", "binding_mismatch", "VM 技术租户隔离验证失败", false)
		}
	}
	if vm, err = s.ensureVMProxy(ctx, w, client); err != nil {
		return err
	}
	if w.Binding.CredentialDigest != w.Binding.ImportedDigest {
		if err = s.importCredentials(ctx, w, a, vm, client); err != nil {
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
		return vm2apiFailure("inspect_vm", "credentials_missing", "VM 凭证尚未就绪", false)
	}
	if vm.VM.Status != "running" {
		err = s.mutate(ctx, w, func(ctx context.Context) error {
			return client.vmAction(ctx, w.Binding.VMID, "start", map[string]any{})
		})
		if err != nil {
			return err
		}
	}
	err = s.mutate(ctx, w, func(ctx context.Context) error {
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
		return vm2apiFailure("inspect_vm", "vm_unavailable", "VM 运行与调度状态验证失败", true)
	}
	client.rememberOwner(w.Binding.VMID, c.TenantUserID, a.Platform)
	err = s.mutate(ctx, w, func(ctx context.Context) error {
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
