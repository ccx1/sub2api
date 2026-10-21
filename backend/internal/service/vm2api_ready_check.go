package service

import (
	"context"
	"crypto/subtle"
	"net/http"
	"net/url"
)

func vm2apiCanInspectReady(b *VM2APIAccountBinding, a *Account) bool {
	return b.KeyID != "" && b.KeyCiphertext != "" && b.ImportedDigest != "" &&
		b.ImportedDigest == b.CredentialDigest && b.HandoffCiphertext == "" && !vm2apiSecretCredentials(a)
}

func (s *VM2APIService) inspectReady(ctx context.Context, w *VM2APIWork, a *Account, c *VM2APIConnection, client *vm2apiClient) error {
	vm, err := client.vm(ctx, w.Binding.VMID)
	if vm.DetailLoaded && (vm.VM.ID != w.Binding.VMID || vm.VM.Platform != a.Platform ||
		!vm.VM.ProxyConfigured || !vm.VM.CanImportCredential || !vm.VM.HasToken ||
		vm.VM.Status != "running" || !vm.VM.Schedulable || !vm.kernelReady()) {
		w.ReadinessLost = true
	}
	if err != nil {
		return err
	}
	if vm.VM.ID != w.Binding.VMID || vm.VM.Platform != a.Platform || vm.VM.OwnerUserID != c.TenantUserID {
		return vm2apiFailure("verify_owner", "binding_mismatch", "远端 VM 身份、平台或属主不匹配", false)
	}
	client.rememberOwner(w.Binding.VMID, c.TenantUserID, a.Platform)
	if !vm.VM.ProxyConfigured || !vm.VM.CanImportCredential {
		return vm2apiFailure("configure_proxy", "proxy_unavailable", "VM 出口不可用，请检查 vm2api 代理池", true)
	}
	if !vm.VM.HasToken {
		return vm2apiFailure("inspect_vm", "credentials_missing", "VM 凭证缺失，请重新授权", false)
	}
	if vm.VM.Status != "running" || !vm.VM.Schedulable || !vm.kernelReady() {
		w.ReadinessLost = true
		return s.provision(ctx, w, a, c, client)
	}
	active, err := verifyVM2APIReadyKey(ctx, w, a, c, client, s.encryptor)
	if err != nil {
		return err
	}
	if !active {
		w.ReadinessLost = true
		return s.provision(ctx, w, a, c, client)
	}
	if _, err = s.current(ctx, w); err != nil {
		return err
	}
	w.Binding.ObservedState = "ready"
	// 只读巡检通过也走 CompleteReady：账号变化后被降级的调度镜像要在这里恢复为 ready，
	// 镜像本来就是 ready 时仓储层不改账号行、不发调度事件。
	if err = s.repo.CompleteReady(ctx, w.Lease, w.Binding); err != nil {
		return err
	}
	s.alignConcurrency(ctx, w, a, client, vm)
	return nil
}

// alignConcurrency 把账号并发同步到 VM 槽位和专属 Key：账号并发调大后，远端仍按旧上限排队或拒绝。
// 放在就绪确认之后、尽力而为——失败不影响就绪结论，下一轮巡检再试；只有不一致时才发请求。
func (s *VM2APIService) alignConcurrency(ctx context.Context, w *VM2APIWork, a *Account, client *vm2apiClient, vm *vm2apiVMReply) {
	if want := vm2apiVMConcurrency(a); want > 0 && vm.VM.MaxConcurrency.Known && vm.VM.MaxConcurrency.Value != want {
		_ = s.mutate(ctx, w, func(ctx context.Context) error {
			return client.call(ctx, http.MethodPatch, "/vms/"+url.PathEscape(w.Binding.VMID), map[string]any{"max_concurrency": want}, nil)
		})
	}
	keys, err := client.cachedKeys(ctx)
	if err != nil {
		return
	}
	key, ok := vm2apiFindKey(keys, w.Binding.KeyID)
	if want := vm2apiKeyConcurrency(a); ok && key.MaxConcurrency != nil && *key.MaxConcurrency != want {
		_ = s.mutate(ctx, w, func(ctx context.Context) error {
			return client.call(ctx, http.MethodPatch, "/api-keys/"+url.PathEscape(key.ID), map[string]any{"max_concurrency": want}, nil)
		})
	}
}

func vm2apiFindKey(keys []vm2apiKey, id string) (vm2apiKey, bool) {
	for _, key := range keys {
		if key.ID == id {
			return key, true
		}
	}
	return vm2apiKey{}, false
}

func verifyVM2APIReadyKey(ctx context.Context, w *VM2APIWork, a *Account, c *VM2APIConnection, client *vm2apiClient, encryptor SecretEncryptor) (bool, error) {
	keys, err := client.cachedKeys(ctx)
	if err != nil {
		return false, err
	}
	if key, ok := vm2apiFindKey(keys, w.Binding.KeyID); !ok || key.Status != "active" || !key.matches(w, a, c) {
		// 缓存列表只用来确认正常情况；得出“丢失、停用、不匹配”结论前实时重读一次，避免旧列表误判。
		client.forgetKeys()
		if keys, err = client.cachedKeys(ctx); err != nil {
			return false, err
		}
	}
	key, ok := vm2apiFindKey(keys, w.Binding.KeyID)
	if !ok {
		return false, vm2apiFailure("verify_key", "credentials_missing", "VM 专属密钥已不存在，请检查 vm2api", false)
	}
	if !key.matches(w, a, c) {
		return false, vm2apiFailure("verify_key", "binding_mismatch", "远端 VM 专属密钥 scope 或属主不匹配", false)
	}
	if key.Status != "active" {
		w.ReadinessLost = true
	}
	plain, err := encryptor.Decrypt(w.Binding.KeyCiphertext)
	if err != nil {
		return false, vm2apiFailure("verify_key", "credentials_invalid", "VM 专属密钥解密失败", false)
	}
	if !client.revealVerified(key.ID, plain) {
		var reply struct {
			Key string `json:"key"`
		}
		if err = client.call(ctx, http.MethodPost, "/api-keys/"+url.PathEscape(key.ID)+"/reveal", map[string]any{}, &reply); err != nil {
			return false, err
		}
		matched := plain != "" && subtle.ConstantTimeCompare([]byte(plain), []byte(reply.Key)) == 1
		client.rememberReveal(key.ID, plain, matched)
		if !matched {
			return false, vm2apiFailure("verify_key", "binding_mismatch", "远端密钥与当前持久化密钥不一致，禁止覆盖", false)
		}
	}
	return key.Status == "active", nil
}
