package service

import (
	"context"
	"errors"
	"net/http"
)

func (s *VM2APIService) processCPSHostingWork(ctx context.Context, w *VM2APIWork, account *Account, connection *VM2APIConnection) error {
	client, err := s.cpsHostingClient(connection)
	if err != nil {
		return err
	}
	cpsHostingInitializeBinding(w.Binding)
	if w.Binding.DesiredState != "ready" {
		return s.cpsHostingStop(ctx, w, client, w.Binding.DesiredState == "deleted")
	}
	if !connection.Enabled || account == nil || account.Platform != PlatformOpenAI || account.IsShadow() ||
		(account.Type != AccountTypeOAuth && account.Type != AccountTypeSetupToken) {
		return cpsHostingFailure("reconcile", "connection_invalid", "CPS 托管仅支持已启用连接下的 OpenAI OAuth 账号")
	}
	w.ReadinessLost = !vm2apiCanInspectReady(w.Binding, account)
	if !w.ReadinessLost {
		_, err = client.inspectScope(ctx, w.Binding)
		if err == nil {
			_, err = s.cpsHostingVerifyKey(ctx, w.Binding, client)
		}
		if err != nil {
			var failure *vm2apiFailureError
			w.ReadinessLost = errors.As(err, &failure) && failure.code != "invalid_response"
			return err
		}
		return s.cpsHostingCompleteReady(ctx, w, account, connection, client)
	}
	handoff, err := s.cpsHostingPrepare(ctx, w, account)
	if err != nil {
		return err
	}
	if err = s.cpsHostingEnsureGroup(ctx, w, client); err != nil {
		return err
	}
	if w.Binding.KeyID != "" {
		if err = s.cpsHostingSetKeyEnabled(ctx, w, client, false); err != nil {
			return err
		}
	}
	if err = s.cpsHostingImport(ctx, w, handoff, connection, client); err != nil {
		return err
	}
	if err = s.cpsHostingEnsureKey(ctx, w, client); err != nil {
		return err
	}
	return s.cpsHostingCompleteReady(ctx, w, account, connection, client)
}

func (s *VM2APIService) cpsHostingCompleteReady(ctx context.Context, w *VM2APIWork, account *Account, connection *VM2APIConnection, client *cpsHostingClient) error {
	remote, err := client.inspectScope(ctx, w.Binding)
	if err != nil {
		return err
	}
	if remote.Status == "error" {
		w.ReadinessLost = true
		return cpsHostingFailure("inspect_vm", "credentials_invalid", "CPS 账号凭据异常，请在远端核验或重新授权")
	}
	if !remote.Enabled {
		w.ReadinessLost = true
	}
	if err = s.cpsHostingSetAccountEnabled(ctx, w, client, true); err != nil {
		return err
	}
	if err = s.cpsHostingSetKeyEnabled(ctx, w, client, true); err != nil {
		return err
	}
	if _, err = s.verifyCPSHostingBinding(ctx, account, w.Binding, connection, client); err != nil {
		w.ReadinessLost = true
		return err
	}
	if _, err = s.current(ctx, w); err != nil {
		return err
	}
	w.Binding.ObservedState = "ready"
	w.Binding.HandoffCiphertext = ""
	return s.repo.CompleteReady(ctx, w.Lease, w.Binding)
}

func (s *VM2APIService) cpsHostingStop(ctx context.Context, w *VM2APIWork, client *cpsHostingClient, remove bool) error {
	b := w.Binding
	if err := s.cpsHostingRecoverCleanup(ctx, w, client); err != nil {
		return err
	}
	if b.KeyID != "" {
		present, err := client.keyPresent(ctx, b)
		if err != nil {
			return err
		}
		if present {
			if err := s.cpsHostingSetKeyEnabled(ctx, w, client, false); err != nil {
				return err
			}
		}
	}
	if b.ProviderState["remote_account_id"] != "" {
		_, err := client.account(ctx, b.ProviderState["remote_account_id"])
		if err != nil && !vm2apiHasStatus(err, http.StatusNotFound) {
			return err
		}
		if err == nil {
			if err = s.cpsHostingSetAccountEnabled(ctx, w, client, false); err != nil {
				return err
			}
		}
	}
	if remove {
		if err := s.cpsHostingDeleteResources(ctx, w, client); err != nil {
			return err
		}
	}
	if _, err := s.current(ctx, w); err != nil {
		return err
	}
	b.ObservedState = "stopped"
	if remove {
		b.ObservedState = "deleted"
	}
	b.HandoffCiphertext = ""
	return s.repo.SaveBinding(ctx, w.Lease, b)
}

// 创建回复丢失时只按持久化归属标记找回，不猜测账号或采用任意同名资源。
func (s *VM2APIService) cpsHostingRecoverCleanup(ctx context.Context, w *VM2APIWork, client *cpsHostingClient) error {
	b := w.Binding
	if b.ProviderState["owner_token"] == "" {
		if b.ProviderState["remote_group_id"] != "" || b.ProviderState["remote_account_id"] != "" || b.KeyID != "" {
			return cpsHostingFailure("verify_owner", "binding_mismatch", "CPS 资源归属信息缺失，保留清理任务")
		}
		return nil
	}
	groups, err := client.groups(ctx, cpsHostingName(b))
	if err != nil {
		return err
	}
	found := false
	for _, group := range groups {
		if group.Name != cpsHostingName(b) {
			continue
		}
		if group.Description != "sub2api:"+b.ProviderState["owner_token"] || found ||
			(b.ProviderState["remote_group_id"] != "" && b.ProviderState["remote_group_id"] != group.ID) {
			return cpsHostingFailure("verify_owner", "binding_mismatch", "CPS 清理分组归属不匹配")
		}
		b.ProviderState["remote_group_id"], found = group.ID, true
	}
	if found {
		members, err := client.accounts(ctx, b.ProviderState["remote_group_id"])
		if err != nil {
			return err
		}
		if len(members) > 1 {
			return cpsHostingFailure("verify_owner", "binding_mismatch", "CPS 清理分组包含其它账号")
		}
		if len(members) == 1 {
			if !cpsHostingIdentityMatches(&members[0], b) || members[0].Name != cpsHostingName(b) ||
				(b.ProviderState["remote_account_id"] != "" && b.ProviderState["remote_account_id"] != members[0].ID) {
				return cpsHostingFailure("verify_owner", "binding_mismatch", "CPS 清理账号归属不匹配")
			}
			b.ProviderState["remote_account_id"] = members[0].ID
		}
	}
	if _, attempted := vm2apiImportAttempt(b); attempted && b.ProviderState["remote_account_id"] == "" {
		return cpsHostingFailure("import_credentials", "sync_pending", "CPS 导入结果未知，保留清理任务等待远端收敛")
	}
	if b.KeyCiphertext != "" && b.KeyID == "" {
		keys, err := client.keys(ctx, cpsHostingName(b))
		if err != nil {
			return err
		}
		for _, key := range keys {
			if key.Name == cpsHostingName(b) {
				if b.KeyID != "" {
					return cpsHostingFailure("verify_key", "binding_mismatch", "CPS 清理存在重复密钥")
				}
				b.KeyID = key.ID
			}
		}
	}
	return s.repo.SaveBinding(ctx, w.Lease, b)
}
