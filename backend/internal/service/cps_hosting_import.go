package service

import (
	"context"
	"errors"
	"net/http"
	"time"
)

func (s *VM2APIService) cpsHostingImport(ctx context.Context, w *VM2APIWork, account *Account, connection *VM2APIConnection, client *cpsHostingClient) error {
	b := w.Binding
	group := b.ProviderState["remote_group_id"]
	if !cpsHostingID(group) {
		return cpsHostingFailure("verify_owner", "binding_mismatch", "CPS 导入必须绑定已核验的专属分组")
	}
	members, err := client.accounts(ctx, group)
	if err != nil {
		return err
	}
	if len(members) > 1 {
		return cpsHostingFailure("verify_owner", "binding_mismatch", "CPS 专属分组存在其它账号，禁止导入")
	}
	if len(members) == 1 {
		remote := &members[0]
		if !cpsHostingIdentityMatches(remote, b) || remote.Name != cpsHostingName(b) ||
			(b.ProviderState["remote_account_id"] != "" && b.ProviderState["remote_account_id"] != remote.ID) {
			return cpsHostingFailure("verify_owner", "binding_mismatch", "CPS 专属分组账号归属不匹配")
		}
		if b.ProviderState["remote_account_id"] == "" {
			if _, attempted := vm2apiImportAttempt(b); !attempted {
				return cpsHostingFailure("verify_owner", "binding_mismatch", "CPS 专属分组已存在未交接的账号")
			}
			b.ProviderState["remote_account_id"] = remote.ID
		}
		if b.ImportedDigest == b.CredentialDigest {
			_, err = client.inspectScope(ctx, b)
			return err
		}
		if _, attempted := vm2apiImportAttempt(b); attempted {
			// 回复丢失后只采纳可核验的已落库账号，不再重推可能已轮换的 RT。
			if remote.Status == "error" || b.ProviderState["import_existing"] == "true" &&
				b.ProviderState["confirmed_import_digest"] != b.CredentialDigest {
				return cpsHostingFailure("import_credentials", "sync_pending", "CPS 导入结果尚未确认，请检查远端账号或重新授权")
			}
			b.ImportedDigest = b.CredentialDigest
			return s.repo.SaveBinding(ctx, w.Lease, b)
		}
	}
	if b.ProviderState["remote_account_id"] != "" {
		if _, err = client.inspectScope(ctx, b); err != nil {
			return err
		}
	}
	if _, attempted := vm2apiImportAttempt(b); attempted {
		return cpsHostingFailure("import_credentials", "sync_pending", "CPS 导入执行结果未知，保留交接资料等待核实，禁止重复推送令牌")
	}
	if err = s.cpsHostingRejectRemoteDuplicate(ctx, b, client); err != nil {
		return err
	}
	previous := b.ImportedDigest
	b.ProviderState["import_existing"] = "false"
	if b.ProviderState["remote_account_id"] != "" {
		b.ProviderState["import_existing"] = "true"
	}
	b.ImportedDigest = vm2apiImportAttemptMarker(time.Now(), b.CredentialDigest)
	if err = s.repo.SaveBinding(ctx, w.Lease, b); err != nil {
		return err
	}
	var result struct {
		AccountIDs []string `json:"accountIds"`
	}
	sent := false
	err = s.mutate(ctx, w, func(ctx context.Context) error {
		if err := s.cpsHostingRejectRemoteDuplicate(ctx, b, client); err != nil {
			return err
		}
		sent = true
		return client.call(ctx, http.MethodPost, "/api/admin/accounts/import", cpsHostingImportBody(w, account, connection), &result)
	})
	if err != nil {
		if cpsHostingImportRejected(err, sent) {
			b.ImportedDigest = previous
			_ = s.repo.SaveBinding(ctx, w.Lease, b)
		}
		return err
	}
	if len(result.AccountIDs) != 1 || !cpsHostingID(result.AccountIDs[0]) ||
		(b.ProviderState["remote_account_id"] != "" && b.ProviderState["remote_account_id"] != result.AccountIDs[0]) {
		return cpsHostingFailure("import_credentials", "binding_mismatch", "CPS 导入返回的账号与当前绑定不一致，保留交接资料")
	}
	b.ProviderState["remote_account_id"] = result.AccountIDs[0]
	b.ProviderState["confirmed_import_digest"] = b.CredentialDigest
	if err = s.repo.SaveBinding(ctx, w.Lease, b); err != nil {
		return err
	}
	if _, err = client.inspectScope(ctx, b); err != nil {
		return err
	}
	b.ImportedDigest = b.CredentialDigest
	return s.repo.SaveBinding(ctx, w.Lease, b)
}

func (s *VM2APIService) cpsHostingRejectRemoteDuplicate(ctx context.Context, b *VM2APIAccountBinding, client *cpsHostingClient) error {
	accounts, err := client.accounts(ctx, "")
	if err != nil {
		return err
	}
	for i := range accounts {
		remote := &accounts[i]
		if cpsHostingIdentityMatches(remote, b) && remote.ID != b.ProviderState["remote_account_id"] {
			return cpsHostingFailure("import_credentials", "duplicate_account", "同一 OpenAI 身份已存在于 CPS，禁止覆盖未绑定账号")
		}
	}
	return nil
}

func cpsHostingImportRejected(err error, sent bool) bool {
	if !sent {
		return true
	}
	var remote *vm2apiHTTPError
	if errors.As(err, &remote) {
		return remote.Status < 500 && remote.Status != http.StatusRequestTimeout
	}
	var transport *vm2apiTransportError
	return errors.As(err, &transport) && transport.Unsent
}

func cpsHostingImportBody(w *VM2APIWork, account *Account, connection *VM2APIConnection) map[string]any {
	tokens := map[string]any{}
	for _, key := range []string{"access_token", "refresh_token", "id_token"} {
		if value := account.GetCredential(key); value != "" {
			tokens[key] = value
		}
	}
	body := map[string]any{
		"provider": PlatformOpenAI, "data": map[string]any{"name": cpsHostingName(w.Binding), "tokens": tokens},
		"settings": map[string]any{"enabled": false, "concurrencyLimit": nil, "weight": 100,
			"groupIds": []string{w.Binding.ProviderState["remote_group_id"]}},
	}
	if connection.ProxyID != "" {
		body["outboundProxyId"] = connection.ProxyID
	}
	return body
}
