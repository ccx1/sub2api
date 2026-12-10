package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type openAICredentialHealthOwnerKey struct{}
type openAICredentialHealthOwner struct {
	selectedID int64
	account    *Account
}

const openAICredentialHealthOwnerGinKey = "openai_credential_health_owner"

func frozenOpenAICredentialOwner(selectedID int64, account *Account) openAICredentialHealthOwner {
	if account == nil {
		return openAICredentialHealthOwner{}
	}
	copy := *account
	copy.Credentials = cloneAccountImportMap(account.Credentials)
	copy.Extra = cloneAccountImportMap(account.Extra)
	copy.ProxyID = cloneAccountValuePointer(account.ProxyID)
	return openAICredentialHealthOwner{selectedID: selectedID, account: &copy}
}

func (s *OpenAIGatewayService) getOpenAIRequestCredentialForHealth(ctx context.Context, c *gin.Context, selected *Account) (string, string, error) {
	if c != nil {
		c.Set(openAICredentialHealthOwnerGinKey, openAICredentialHealthOwner{})
	}
	owner, err := resolveCredentialAccount(ctx, s.accountRepo, selected)
	if err != nil {
		return "", "", err
	}
	if s.isOpenAICredentialSnapshotBlocked(owner) {
		return "", "", denyOpenAITurn("credential_snapshot_rejected")
	}
	token, mode, err := s.GetAccessToken(ctx, owner)
	if err != nil {
		return "", "", err
	}
	// TokenProvider缓存可能已经更新；仅相同bearer的快照可作为后续健康证据。
	expected := owner.GetOpenAIAccessToken()
	if owner.IsOpenAIApiKey() {
		expected = owner.GetOpenAIProtocolAPIKey()
	}
	if c != nil && strings.TrimSpace(token) != "" && token == expected {
		c.Set(openAICredentialHealthOwnerGinKey, frozenOpenAICredentialOwner(selected.ID, owner))
	}
	return token, mode, nil
}

func withOpenAICredentialOwnerFromGin(ctx context.Context, c *gin.Context, selected *Account) context.Context {
	owner := openAICredentialHealthOwner{}
	if c != nil && selected != nil {
		if raw, exists := c.Get(openAICredentialHealthOwnerGinKey); exists {
			if frozen, ok := raw.(openAICredentialHealthOwner); ok && frozen.selectedID == selected.ID {
				owner = frozen
			}
		}
	}
	if c != nil && c.Request != nil {
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), openAICredentialHealthOwnerKey{}, owner))
	}
	return context.WithValue(ctx, openAICredentialHealthOwnerKey{}, owner)
}

func openAICredentialHealthAccount(ctx context.Context, selected *Account) *Account {
	if ctx != nil {
		if frozen, ok := ctx.Value(openAICredentialHealthOwnerKey{}).(openAICredentialHealthOwner); ok {
			if frozen.selectedID == selected.ID {
				return frozen.account
			}
			return nil
		}
	}
	return nil
}

type openAICredentialRuntimeKey struct{ accountID int64 }
type openAICredentialRuntimeBlock struct {
	identity [32]byte
	until    time.Time
}

func openAICredentialRuntimeIdentity(account *Account) [32]byte {
	body, _ := json.Marshal(struct {
		Credentials map[string]any
		Proxy       *int64
		Status      string
		Schedulable bool
		UpdatedAt   time.Time
	}{account.Credentials, account.ProxyID, account.Status, account.Schedulable, account.UpdatedAt})
	return sha256.Sum256(body)
}

func (s *OpenAIGatewayService) blockOpenAICredentialSnapshot(account *Account, cooldown time.Duration) {
	if cooldown <= 0 {
		cooldown = openAIStopSchedulingBridgeCooldown
	}
	s.openaiAccountRuntimeBlockUntil.Store(openAICredentialRuntimeKey{account.ID}, openAICredentialRuntimeBlock{openAICredentialRuntimeIdentity(account), time.Now().Add(cooldown)})
}

func (s *OpenAIGatewayService) isOpenAICredentialSnapshotBlocked(account *Account) bool {
	key := openAICredentialRuntimeKey{account.ID}
	if raw, ok := s.openaiAccountRuntimeBlockUntil.Load(key); ok {
		if block, valid := raw.(openAICredentialRuntimeBlock); valid && time.Now().Before(block.until) {
			return block.identity == openAICredentialRuntimeIdentity(account)
		}
		s.openaiAccountRuntimeBlockUntil.Delete(key)
	}
	return false
}

func withOpenAICredentialTokenSnapshot(ctx context.Context, c *gin.Context, account *Account, token string) context.Context {
	owner := openAICredentialHealthOwner{}
	if account != nil && !account.IsShadow() && token != "" && token == account.GetOpenAIAccessToken() {
		owner = frozenOpenAICredentialOwner(account.ID, account)
	}
	if c != nil {
		c.Set(openAICredentialHealthOwnerGinKey, owner)
	}
	return withOpenAICredentialOwnerFromGin(context.WithValue(ctx, openAICredentialHealthOwnerKey{}, owner), c, account)
}
