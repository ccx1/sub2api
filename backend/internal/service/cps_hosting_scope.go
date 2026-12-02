package service

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

func (s *VM2APIService) cpsHostingPrepare(ctx context.Context, w *VM2APIWork, account *Account) (*Account, error) {
	if err := s.prepareHandoff(ctx, w, account); err != nil {
		return nil, err
	}
	if w.Binding.ProviderState == nil {
		w.Binding.ProviderState = map[string]string{}
	}
	b := w.Binding
	if b.ProviderState["owner_token"] == "" {
		b.ProviderState["owner_token"] = uuid.NewString()
	}
	handoff := *account
	if b.HandoffCiphertext != "" {
		handoff = Account{}
		raw, err := s.encryptor.Decrypt(b.HandoffCiphertext)
		if err != nil || json.Unmarshal([]byte(raw), &handoff) != nil || handoff.Platform != PlatformOpenAI {
			return nil, cpsHostingFailure("import_credentials", "credentials_invalid", "CPS 交接凭据不可用")
		}
	}
	metadata := VM2APIIdentityMetadata(&handoff)
	user, workspace := "", ""
	// 与 CPS 的导入解析保持同一优先级，不能用可编辑的附带身份字段绕过重复预检。
	for _, key := range []string{"id_token", "access_token"} {
		if claims := sharedOpenAIPlanClaims(handoff.GetCredential(key)); claims != nil {
			if user == "" {
				user = claims.ChatGPTUserID
			}
			if workspace == "" {
				workspace = claims.ChatGPTAccountID
			}
		}
	}
	if !vm2apiSecretCredentials(&handoff) && b.ImportedDigest != "" {
		user, workspace = b.ProviderState["expected_user_id"], b.ProviderState["expected_account_id"]
	}
	email, _ := metadata["email"].(string)
	if user == "" || workspace == "" {
		return nil, cpsHostingFailure("import_credentials", "credentials_invalid", "CPS 托管需要可核验的 OpenAI 用户与工作区身份，请重新授权")
	}
	if b.ProviderState["expected_user_id"] != "" &&
		(b.ProviderState["expected_user_id"] != user || b.ProviderState["expected_account_id"] != workspace) {
		return nil, cpsHostingFailure("verify_owner", "binding_mismatch", "CPS 托管身份已改变，请使用新账号绑定")
	}
	b.ProviderState["expected_user_id"] = user
	b.ProviderState["expected_account_id"] = workspace
	b.ProviderState["expected_email"] = email
	if err := s.repo.SaveBinding(ctx, w.Lease, b); err != nil {
		return nil, err
	}
	if err := s.rejectDuplicateIdentity(ctx, w, account); err != nil {
		return nil, err
	}
	return &handoff, nil
}

func cpsHostingIdentityMatches(account *cpsHostingAccount, b *VM2APIAccountBinding) bool {
	return account != nil && account.Provider == PlatformOpenAI && account.AuthenticationKind == "oauth" &&
		b.ProviderState["expected_user_id"] != "" && b.ProviderState["expected_account_id"] != "" &&
		account.UserID == b.ProviderState["expected_user_id"] && account.AccountID == b.ProviderState["expected_account_id"]
}

func (c *cpsHostingClient) ownedGroup(ctx context.Context, b *VM2APIAccountBinding) (*cpsHostingGroup, error) {
	groups, err := c.groups(ctx, cpsHostingName(b))
	if err != nil {
		return nil, err
	}
	for _, group := range groups {
		if group.ID == b.ProviderState["remote_group_id"] && cpsHostingGroupOwned(group, b) {
			return &group, nil
		}
	}
	return nil, cpsHostingFailure("verify_owner", "binding_mismatch", "CPS 专属分组不存在或归属不匹配")
}

func (c *cpsHostingClient) inspectScope(ctx context.Context, b *VM2APIAccountBinding) (*cpsHostingAccount, error) {
	if b == nil || !cpsHostingID(b.ProviderState["remote_account_id"]) || !cpsHostingID(b.ProviderState["remote_group_id"]) {
		return nil, cpsHostingFailure("verify_owner", "binding_mismatch", "CPS 托管绑定尚未确认")
	}
	if _, err := c.ownedGroup(ctx, b); err != nil {
		return nil, err
	}
	members, err := c.accounts(ctx, b.ProviderState["remote_group_id"])
	if err != nil {
		return nil, err
	}
	if len(members) != 1 || members[0].ID != b.ProviderState["remote_account_id"] {
		return nil, cpsHostingFailure("verify_owner", "binding_mismatch", "CPS 专属分组必须仅包含当前托管账号")
	}
	account, err := c.account(ctx, b.ProviderState["remote_account_id"])
	if err != nil {
		return nil, err
	}
	if !cpsHostingIdentityMatches(account, b) || account.Name != cpsHostingName(b) ||
		len(account.Groups) != 1 || account.Groups[0].ID != b.ProviderState["remote_group_id"] {
		return nil, cpsHostingFailure("verify_owner", "binding_mismatch", "CPS 账号身份或专属分组不匹配")
	}
	return account, nil
}

func (s *VM2APIService) verifyCPSHostingBinding(ctx context.Context, a *Account, b *VM2APIAccountBinding, c *VM2APIConnection, client *cpsHostingClient) (*cpsHostingAccount, error) {
	if a == nil || b == nil || c == nil || a.Platform != PlatformOpenAI || c.HostingProvider() != ExternalHostingProviderCPS || b.ConnectionID != c.ID {
		return nil, ErrVM2APINotReady
	}
	account, err := client.inspectScope(ctx, b)
	if err != nil {
		return nil, err
	}
	key, err := s.cpsHostingVerifyKey(ctx, b, client)
	if err != nil {
		return nil, err
	}
	if b.DesiredState == "ready" && (!account.Enabled || !key.Enabled || len(key.Groups) != 1 || !key.Groups[0].Enabled || account.Status == "error") {
		return nil, cpsHostingFailure("inspect_vm", "binding_mismatch", "CPS 账号或专属密钥尚未就绪")
	}
	return account, nil
}

func (s *VM2APIService) resolveCPSHostingAccount(ctx context.Context, account *Account, binding *VM2APIAccountBinding, connection *VM2APIConnection) (*VM2APIResolvedAccount, error) {
	client, err := s.cpsHostingClient(connection)
	if err != nil {
		return nil, err
	}
	if _, err = s.verifyCPSHostingBinding(ctx, account, binding, connection, client); err != nil {
		return nil, err
	}
	if err = s.cpsHostingResolveCurrent(ctx, binding, connection); err != nil {
		return nil, err
	}
	key, err := s.encryptor.Decrypt(binding.KeyCiphertext)
	if err != nil || strings.TrimSpace(key) == "" {
		return nil, ErrVM2APINotReady
	}
	return &VM2APIResolvedAccount{BaseURL: connection.BaseURL, APIKey: key, VMID: binding.VMID}, nil
}

func (s *VM2APIService) cpsHostingResolveCurrent(ctx context.Context, original *VM2APIAccountBinding, connection *VM2APIConnection) error {
	state, err := s.repo.CurrentAccount(ctx, original.AccountID)
	if err != nil {
		return err
	}
	binding, err := s.repo.GetBinding(ctx, original.AccountID)
	if err != nil {
		return err
	}
	freshConnection, err := s.repo.GetConnection(ctx, original.ConnectionID)
	if err != nil {
		return err
	}
	if binding == nil || freshConnection == nil || s.effectiveDesiredState(ctx, state, freshConnection) != "ready" ||
		state.Account.GetExtraString("vm2api_connection_id") != original.ConnectionID ||
		binding.Generation != original.Generation || binding.ConnectionID != original.ConnectionID ||
		binding.DesiredState != "ready" || binding.ObservedState != "ready" || binding.KeyID != original.KeyID ||
		binding.KeyCiphertext != original.KeyCiphertext || !maps.Equal(binding.ProviderState, original.ProviderState) ||
		freshConnection.HostingProvider() != ExternalHostingProviderCPS || freshConnection.BaseURL != connection.BaseURL ||
		freshConnection.ManagementKeyCiphertext != connection.ManagementKeyCiphertext {
		return ErrVM2APIChanged
	}
	return nil
}

func (s *VM2APIService) cpsHostingSetAccountEnabled(ctx context.Context, w *VM2APIWork, client *cpsHostingClient, enabled bool) error {
	account, err := client.inspectScope(ctx, w.Binding)
	if err != nil {
		return err
	}
	if account.Enabled == enabled {
		return nil
	}
	if err = s.mutate(ctx, w, func(ctx context.Context) error {
		return client.call(ctx, http.MethodPost, "/api/admin/accounts/batch-update", map[string]any{
			"accountIds": []string{account.ID}, "enabled": enabled}, nil)
	}); err != nil {
		return err
	}
	account, err = client.account(ctx, account.ID)
	if err != nil {
		return err
	}
	if account.Enabled != enabled {
		return cpsHostingFailure("inspect_vm", "sync_pending", "CPS 账号启停尚未确认")
	}
	return nil
}
