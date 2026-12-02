package service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"

	"github.com/google/uuid"
)

func (s *VM2APIService) cpsHostingEnsureGroup(ctx context.Context, w *VM2APIWork, client *cpsHostingClient) error {
	b := w.Binding
	if b.ProviderState["remote_group_id"] != "" {
		_, err := client.ownedGroup(ctx, b)
		return err
	}
	groups, err := client.groups(ctx, cpsHostingName(b))
	if err != nil {
		return err
	}
	for _, group := range groups {
		if group.Name != cpsHostingName(b) {
			continue
		}
		if group.Description != "sub2api:"+b.ProviderState["owner_token"] || b.ProviderState["remote_group_id"] != "" {
			return cpsHostingFailure("verify_owner", "binding_mismatch", "CPS 存在非当前托管创建的同名分组")
		}
		b.ProviderState["remote_group_id"] = group.ID
	}
	if b.ProviderState["remote_group_id"] == "" {
		var created struct{ ID string }
		err = s.mutate(ctx, w, func(ctx context.Context) error {
			return client.call(ctx, http.MethodPost, "/api/admin/account-groups/create", map[string]any{
				"name": cpsHostingName(b), "description": "sub2api:" + b.ProviderState["owner_token"], "color": "#10B981FF"}, &created)
		})
		if err != nil {
			return err
		}
		if !cpsHostingID(created.ID) {
			return cpsHostingFailure("verify_owner", "invalid_response", "CPS 未返回有效专属分组标识")
		}
		b.ProviderState["remote_group_id"] = created.ID
	}
	return s.repo.SaveBinding(ctx, w.Lease, b)
}

func (s *VM2APIService) cpsHostingEnsureKey(ctx context.Context, w *VM2APIWork, client *cpsHostingClient) error {
	b := w.Binding
	if !cpsHostingID(b.ProviderState["remote_group_id"]) {
		return cpsHostingFailure("verify_key", "binding_mismatch", "CPS 专属密钥禁止绑定全账号范围")
	}
	if b.KeyCiphertext == "" {
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return cpsHostingFailure("verify_key", "credentials_invalid", "CPS 专属密钥生成失败")
		}
		cipher, err := s.encryptor.Encrypt("sk-cps-" + hex.EncodeToString(raw))
		if err != nil {
			return cpsHostingFailure("verify_key", "credentials_invalid", "CPS 专属密钥加密失败")
		}
		b.KeyCiphertext = cipher
		if err = s.repo.SaveBinding(ctx, w.Lease, b); err != nil {
			return err
		}
	}
	plain, err := s.encryptor.Decrypt(b.KeyCiphertext)
	if err != nil || plain == "" {
		return cpsHostingFailure("verify_key", "credentials_invalid", "CPS 专属密钥不可用")
	}
	keys, err := client.keys(ctx, cpsHostingName(b))
	if err != nil {
		return err
	}
	for _, key := range keys {
		if key.Name != cpsHostingName(b) && key.ID != b.KeyID {
			continue
		}
		if b.KeyID != "" && key.ID != b.KeyID {
			return cpsHostingFailure("verify_key", "binding_mismatch", "CPS 存在非当前托管的同名密钥")
		}
		candidate := *b
		candidate.KeyID = key.ID
		if !cpsHostingKeyScope(key, &candidate) {
			return cpsHostingFailure("verify_key", "binding_mismatch", "CPS 专属密钥范围不匹配")
		}
		remote, err := client.reveal(ctx, key.ID)
		if err != nil {
			return err
		}
		if subtle.ConstantTimeCompare([]byte(plain), []byte(remote)) != 1 {
			return cpsHostingFailure("verify_key", "binding_mismatch", "CPS 同名密钥与持久化凭据不匹配")
		}
		b.KeyID = key.ID
		return s.repo.SaveBinding(ctx, w.Lease, b)
	}
	if b.KeyID != "" {
		return cpsHostingFailure("verify_key", "binding_mismatch", "CPS 原专属密钥已丢失，请检查远端配置")
	}
	var created struct {
		ID           string `json:"id"`
		PlaintextKey string `json:"plaintextKey"`
	}
	err = s.mutate(ctx, w, func(ctx context.Context) error {
		return client.call(ctx, http.MethodPost, "/api/admin/client-keys/create", map[string]any{
			"name": cpsHostingName(b), "groupIds": []string{b.ProviderState["remote_group_id"]},
			"maxConcurrency": 0, "requestsPerMinute": 0, "customKey": plain}, &created)
	})
	if err != nil {
		return err
	}
	if !cpsHostingID(created.ID) || subtle.ConstantTimeCompare([]byte(plain), []byte(created.PlaintextKey)) != 1 {
		return cpsHostingFailure("verify_key", "binding_mismatch", "CPS 新密钥未通过身份核验")
	}
	b.KeyID = created.ID
	if err = s.repo.SaveBinding(ctx, w.Lease, b); err != nil {
		return err
	}
	return s.cpsHostingSetKeyEnabled(ctx, w, client, false)
}

func (s *VM2APIService) cpsHostingSetKeyEnabled(ctx context.Context, w *VM2APIWork, client *cpsHostingClient, enabled bool) error {
	key, err := s.cpsHostingVerifyKey(ctx, w.Binding, client)
	if err != nil {
		return err
	}
	if key.Enabled == enabled {
		return nil
	}
	action := "disable"
	if enabled {
		action = "enable"
	}
	if err = s.mutate(ctx, w, func(ctx context.Context) error {
		return client.call(ctx, http.MethodPost, "/api/admin/client-keys/"+action, map[string]any{"id": key.ID}, nil)
	}); err != nil {
		return err
	}
	key, err = s.cpsHostingVerifyKey(ctx, w.Binding, client)
	if err == nil && key.Enabled != enabled {
		err = cpsHostingFailure("verify_key", "sync_pending", "CPS 专属密钥启停尚未确认")
	}
	return err
}

func cpsHostingInitializeBinding(b *VM2APIAccountBinding) {
	if b.ProviderState == nil {
		b.ProviderState = map[string]string{}
	}
	if b.VMID == "" {
		b.VMID = uuid.NewString()
	}
}
