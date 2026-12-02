package service

import (
	"context"
	"net/http"
)

func (c *cpsHostingClient) keyPresent(ctx context.Context, b *VM2APIAccountBinding) (bool, error) {
	// 已知 ID 的清理必须覆盖重命名后的资源；仅按旧名称查找会误报“已删除”。
	keys, err := c.keys(ctx, "")
	if err != nil {
		return false, err
	}
	for _, key := range keys {
		if key.ID == b.KeyID {
			return true, nil
		}
	}
	return false, nil
}

func (s *VM2APIService) cpsHostingDeleteResources(ctx context.Context, w *VM2APIWork, client *cpsHostingClient) error {
	b := w.Binding
	if b.KeyID != "" {
		present, err := client.keyPresent(ctx, b)
		if err != nil {
			return err
		}
		if present {
			if _, err = s.cpsHostingVerifyKey(ctx, b, client); err != nil {
				return err
			}
			if err = s.mutate(ctx, w, func(ctx context.Context) error {
				return client.call(ctx, http.MethodPost, "/api/admin/client-keys/delete", map[string]any{"id": b.KeyID}, nil)
			}); err != nil && !vm2apiHasStatus(err, http.StatusNotFound) {
				return err
			}
			if present, err = client.keyPresent(ctx, b); err != nil || present {
				if err != nil {
					return err
				}
				return cpsHostingFailure("verify_key", "sync_pending", "CPS 专属密钥删除尚未确认")
			}
		}
	}
	if id := b.ProviderState["remote_account_id"]; id != "" {
		_, err := client.account(ctx, id)
		if err != nil && !vm2apiHasStatus(err, http.StatusNotFound) {
			return err
		}
		if err == nil {
			if _, err = client.inspectScope(ctx, b); err != nil {
				return err
			}
			if err = s.mutate(ctx, w, func(ctx context.Context) error {
				return client.call(ctx, http.MethodPost, "/api/admin/accounts/delete", map[string]any{
					"provider": PlatformOpenAI, "accountIds": []string{id}}, nil)
			}); err != nil && !vm2apiHasStatus(err, http.StatusNotFound) {
				return err
			}
			if _, err = client.account(ctx, id); !vm2apiHasStatus(err, http.StatusNotFound) {
				if err != nil {
					return err
				}
				return cpsHostingFailure("verify_owner", "sync_pending", "CPS 托管账号删除尚未确认")
			}
		}
	}
	return s.cpsHostingDeleteGroup(ctx, w, client)
}

func (s *VM2APIService) cpsHostingDeleteGroup(ctx context.Context, w *VM2APIWork, client *cpsHostingClient) error {
	b := w.Binding
	if b.ProviderState["remote_group_id"] == "" {
		return nil
	}
	groups, err := client.groups(ctx, "")
	if err != nil {
		return err
	}
	for _, group := range groups {
		if group.ID != b.ProviderState["remote_group_id"] {
			continue
		}
		if !cpsHostingGroupOwned(group, b) {
			return cpsHostingFailure("verify_owner", "binding_mismatch", "CPS 清理分组归属不匹配")
		}
		members, err := client.accounts(ctx, group.ID)
		if err != nil {
			return err
		}
		if len(members) != 0 {
			return cpsHostingFailure("verify_owner", "binding_mismatch", "CPS 分组仍含账号，禁止删除")
		}
		if err = s.mutate(ctx, w, func(ctx context.Context) error {
			return client.call(ctx, http.MethodPost, "/api/admin/account-groups/delete", map[string]any{"id": group.ID}, nil)
		}); err != nil && !vm2apiHasStatus(err, http.StatusNotFound) {
			return err
		}
		remaining, err := client.groups(ctx, cpsHostingName(b))
		if err != nil {
			return err
		}
		for _, item := range remaining {
			if item.ID == group.ID {
				return cpsHostingFailure("verify_owner", "sync_pending", "CPS 专属分组删除尚未确认")
			}
		}
		break
	}
	return nil
}
